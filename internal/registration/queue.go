package registration

import (
	"context"
	"fmt"
	"log"
	"time"

	"controlImpresoras/internal/api"
	"controlImpresoras/internal/database"
	"controlImpresoras/internal/pricing"
)

// QueueWorker sincroniza trabajos locales con el POS via la API PHP.
// Implementa la cola persistente descrita en `tarea/Tarea_ColaReintentos.md`.
type QueueWorker struct {
	DB      *database.DB
	API     *api.Client
	Pricing *pricing.PricingRules

	// SyncInterval default 5s.
	SyncInterval time.Duration
	// FlushInterval default 30s.
	FlushInterval time.Duration
	// MaxAttempts antes de marcar como permanente.
	MaxAttempts int
}

func NewQueueWorker(db *database.DB, apiClient *api.Client, rules *pricing.PricingRules) *QueueWorker {
	return &QueueWorker{
		DB:            db,
		API:           apiClient,
		Pricing:       rules,
		SyncInterval:  5 * time.Second,
		FlushInterval: 30 * time.Second,
		MaxAttempts:   10,
	}
}

// RunLoop ejecuta los tres ciclos en paralelo hasta que ctx se cancele:
//   - cada SyncInterval: enviar trabajos no sincronizados recien completados
//   - cada FlushInterval: reintentar trabajos en sync_state
//   - cada 24h: limpieza (delegada a db.CleanOldJobs)
func (q *QueueWorker) RunLoop(ctx context.Context) {
	if q.SyncInterval == 0 {
		q.SyncInterval = 5 * time.Second
	}
	if q.FlushInterval == 0 {
		q.FlushInterval = 30 * time.Second
	}
	if q.MaxAttempts == 0 {
		q.MaxAttempts = 10
	}

	go q.syncLoop(ctx)
	go q.flushLoop(ctx)
}

func (q *QueueWorker) syncLoop(ctx context.Context) {
	t := time.NewTicker(q.SyncInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if err := q.SyncOnce(ctx); err != nil {
				log.Printf("queue: sync error: %v", err)
			}
		}
	}
}

func (q *QueueWorker) flushLoop(ctx context.Context) {
	t := time.NewTicker(q.FlushInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if err := q.FlushPending(ctx); err != nil {
				log.Printf("queue: flush error: %v", err)
			}
		}
	}
}

// SyncOnce envia los trabajos recien completados que aun no se enviaron.
func (q *QueueWorker) SyncOnce(ctx context.Context) error {
	unsynced, err := q.DB.GetUnsyncedJobs()
	if err != nil {
		return err
	}
	if len(unsynced) == 0 {
		return nil
	}

	ident, ok, err := q.DB.GetClientIdentity()
	if err != nil || !ok {
		return err
	}

	for _, j := range unsynced {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err := q.sendOne(ctx, j, ident.ClientUID); err != nil {
			log.Printf("queue: error enviando job %d/%s: %v", j.JobID, j.PrinterName, err)
		}
	}
	return nil
}

// FlushPending reintenta los trabajos en sync_state cuya next_attempt
// ya vencio.
func (q *QueueWorker) FlushPending(ctx context.Context) error {
	pending, err := q.DB.PendingSync(50)
	if err != nil {
		return err
	}
	if len(pending) == 0 {
		return nil
	}
	_, _, err = q.DB.GetClientIdentity()
	if err != nil {
		return err
	}

	for _, p := range pending {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if p.Attempts >= q.MaxAttempts {
			_ = q.DB.EnqueueSync(database.SyncState{
				JobID:       p.JobID,
				PrinterName: p.PrinterName,
				ClientID:    p.ClientID,
				Attempts:    p.Attempts,
				LastError:   p.LastError,
				State:       2, // permanente
				NextAttempt: time.Now().Add(24 * time.Hour).Format("2006-01-02 15:04:05"),
			})
			log.Printf("queue: job %d/%s marcado como permanente tras %d intentos",
				p.JobID, p.PrinterName, p.Attempts)
			continue
		}

		job, err := q.findJob(p.JobID, p.PrinterName)
		if err != nil {
			log.Printf("queue: no se encontro el job %d/%s: %v", p.JobID, p.PrinterName, err)
			continue
		}
		if err := q.sendOne(ctx, *job, p.ClientID); err != nil {
			next := nextAttemptFor(p.Attempts)
			_ = q.DB.MarkSyncFailed(p.JobID, p.PrinterName, p.ClientID, err.Error(), next)
		}
	}
	return nil
}

func (q *QueueWorker) sendOne(ctx context.Context, j database.StoredJob, clientID string) error {
	key, ok, err := q.DB.GetPrinterAPIKey(j.PrinterName)
	if err != nil {
		return err
	}
	if !ok || key.APIKey == "" {
		return &missingAPIKeyError{PrinterName: j.PrinterName}
	}

	cost := q.Pricing.Calculate(
		j.PrinterName, j.UserName, j.MachineName,
		j.TotalPages, j.IsColor != 0,
	)

	// Persistir el costo calculado (el PHP no lo recibe pero el
	// dashboard local lo muestra).
	if cost > 0 {
		_ = q.DB.MarkJobCompleted(
			j.JobID, j.PrinterName,
			j.PagesPrinted, j.SizeBytes,
			j.Success != 0, cost, q.Pricing.Currency,
		)
	}

	cantidad := int(j.TotalPages)
	if cantidad <= 0 {
		cantidad = int(j.PagesPrinted)
	}
	if cantidad <= 0 {
		cantidad = 1
	}
	if cantidad > 1000 {
		cantidad = 1000
	}

	req := api.ImpresionRequest{
		CantidadCopias: cantidad,
		TamBits:        InferTamBits(j.DataType),
		TamImprescion:  InferTamImprescion(j.PrinterName),
		TipoColorBN:    InferTipoColorBN(j.IsColor != 0),
	}

	if _, err := q.API.RegistrarImpresion(ctx, key.APIKey, req); err != nil {
		// Encolar para reintento.
		_ = q.DB.EnqueueSync(database.SyncState{
			JobID:       j.JobID,
			PrinterName: j.PrinterName,
			ClientID:    clientID,
			State:       0,
			LastError:   err.Error(),
		})
		return err
	}

	_ = q.DB.MarkJobSynced(j.JobID, j.PrinterName)
	if clientID != "" {
		_ = q.DB.MarkSyncSuccess(j.JobID, j.PrinterName, clientID)
	}
	return nil
}

// findJob reconstruye un StoredJob a partir de un sync_state pendiente.
// Como los datos no estan en sync_state, los leemos de print_jobs.
func (q *QueueWorker) findJob(jobID uint32, printerName string) (*database.StoredJob, error) {
	jobs, err := q.DB.GetJobs()
	if err != nil {
		return nil, err
	}
	for i := range jobs {
		if jobs[i].JobID == jobID && jobs[i].PrinterName == printerName {
			return &jobs[i], nil
		}
	}
	return nil, fmt.Errorf("job %d en %s no encontrado en print_jobs", jobID, printerName)
}

func nextAttemptFor(attempts int) string {
	var d time.Duration
	switch {
	case attempts < 1:
		d = 30 * time.Second
	case attempts < 2:
		d = 2 * time.Minute
	case attempts < 3:
		d = 10 * time.Minute
	case attempts < 5:
		d = 1 * time.Hour
	default:
		d = 6 * time.Hour
	}
	return time.Now().Add(d).Format("2006-01-02 15:04:05")
}

type missingAPIKeyError struct {
	PrinterName string
}

func (e *missingAPIKeyError) Error() string {
	return "impresora sin api_key local: " + e.PrinterName
}
