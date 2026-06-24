package registration

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"controlImpresoras/internal/api"
	"controlImpresoras/internal/database"
	"controlImpresoras/internal/pricing"
)

func newTestQueue(t *testing.T, handler http.HandlerFunc) (*QueueWorker, *database.DB) {
	t.Helper()
	db, err := database.New(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("db.New: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	// Seed client_identity para que SyncOnce no salte el bucle.
	if err := db.SaveClientIdentity(database.ClientIdentity{
		ClientUID:   "test-uid",
		MachineName: "PC-Test",
		APIBaseURL:  "http://test",
		APIToken:    "tk",
		RemoteID:    1,
		MACAddress:  "AA:BB:CC:DD:EE:FF",
		SyncStatus:  1,
	}); err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)

	apiClient := api.NewClient(srv.URL, "")
	rules := pricing.LoadRulesOrDefault("")

	q := NewQueueWorker(db, apiClient, rules)
	q.SyncInterval = 0
	q.FlushInterval = 0
	q.MaxAttempts = 3
	return q, db
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// seedPrintJob inserta una api_key y un print_job completado+unsynced
// directamente via SQL (no depende de spooler).
func seedPrintJob(t *testing.T, db *database.DB, jobID uint32, printerName, apiKey string, isColor bool) {
	t.Helper()
	if printerName != "" && apiKey != "" {
		if err := db.SavePrinterAPIKey(database.PrinterAPIKey{
			PrinterName: printerName,
			IDImpresora: 1,
			APIKey:      apiKey,
		}); err != nil {
			t.Fatal(err)
		}
	}
	_, err := db.DB().Exec(`INSERT INTO print_jobs (job_id, printer_name, total_pages, pages_printed, is_color, completed_at, success, synced) VALUES (?, ?, ?, ?, ?, datetime('now','localtime'), 1, 0)`,
		jobID, printerName, 3, 3, boolToInt(isColor))
	if err != nil {
		t.Fatalf("seed print_job: %v", err)
	}
}

func TestQueue_SyncOnce_OK(t *testing.T) {
	var receivedAction, receivedAPIKey string
	var receivedCantidad int
	q, db := newTestQueue(t, func(w http.ResponseWriter, r *http.Request) {
		receivedAction = r.URL.Query().Get("action")
		receivedAPIKey = r.URL.Query().Get("api_key")
		var body api.ImpresionRequest
		_ = json.NewDecoder(r.Body).Decode(&body)
		receivedCantidad = body.CantidadCopias
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"success": true,
			"data": map[string]any{
				"id_registro": 1, "id_dispositivo": 1, "id_impresora": 1,
				"impresora": "HP", "cantidad_copias": body.CantidadCopias,
				"fecha_registro": "2026-06-13",
			},
		})
	})

	seedPrintJob(t, db, 100, "HP LaserJet Pro M404", "KEY-1", false)

	if err := q.SyncOnce(context.Background()); err != nil {
		t.Fatalf("SyncOnce: %v", err)
	}
	if receivedAction != "registrar_impresion" {
		t.Errorf("action = %q; want registrar_impresion", receivedAction)
	}
	if receivedAPIKey != "KEY-1" {
		t.Errorf("api_key = %q; want KEY-1", receivedAPIKey)
	}
	if receivedCantidad != 3 {
		t.Errorf("cantidad_copias = %d; want 3", receivedCantidad)
	}

	unsynced, _ := db.GetUnsyncedJobs()
	for _, j := range unsynced {
		if j.JobID == 100 {
			t.Errorf("job 100 sigue unsynced")
		}
	}
}

func TestQueue_SyncOnce_NoAPIKey_Skips(t *testing.T) {
	called := 0
	q, db := newTestQueue(t, func(w http.ResponseWriter, r *http.Request) {
		called++
		w.WriteHeader(http.StatusInternalServerError)
	})
	seedPrintJob(t, db, 200, "Sin API Key", "", false)

	if err := q.SyncOnce(context.Background()); err != nil {
		t.Fatalf("SyncOnce: %v", err)
	}
	if called != 0 {
		t.Errorf("API fue llamada %d veces con api_key vacia; want 0", called)
	}
}

func TestQueue_SyncOnce_5xx_Enqueues(t *testing.T) {
	calls := 0
	q, db := newTestQueue(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"success":false,"message":"boom"}`))
	})
	q.API.SetMaxRetries(1)

	seedPrintJob(t, db, 300, "HP LaserJet", "KEY-1", true)
	_ = q.SyncOnce(context.Background())

	pending, _ := db.PendingSync(10)
	if len(pending) == 0 {
		t.Fatal("pending vacio tras fallo; debio encolar")
	}
	found := false
	for _, p := range pending {
		if p.JobID == 300 && p.PrinterName == "HP LaserJet" {
			found = true
			if p.State != 0 {
				t.Errorf("state = %d; want 0", p.State)
			}
		}
	}
	if !found {
		t.Error("job 300 no esta en sync_state")
	}
	_ = calls
}

func TestQueue_SyncOnce_4xx_NoRetry(t *testing.T) {
	calls := 0
	q, db := newTestQueue(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"success":false,"message":"bad input"}`))
	})
	q.API.SetMaxRetries(5)

	seedPrintJob(t, db, 400, "HP LaserJet", "KEY-1", false)
	_ = q.SyncOnce(context.Background())
	if calls != 1 {
		t.Errorf("API fue llamada %d veces; 4xx no debe reintentar (want 1)", calls)
	}
}

func TestQueue_SyncOnce_ClampsCantidad(t *testing.T) {
	var gotCantidad int
	q, db := newTestQueue(t, func(w http.ResponseWriter, r *http.Request) {
		var body api.ImpresionRequest
		_ = json.NewDecoder(r.Body).Decode(&body)
		gotCantidad = body.CantidadCopias
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"success": true,
			"data":    map[string]any{"id_registro": 1, "cantidad_copias": body.CantidadCopias},
		})
	})

	_, _ = db.DB().Exec(`INSERT INTO print_jobs (job_id, printer_name, total_pages, pages_printed, is_color, completed_at, success, synced) VALUES (?, ?, ?, ?, ?, datetime('now','localtime'), 1, 0)`,
		500, "HP LaserJet", 5000, 5000, 0)
	_ = db.SavePrinterAPIKey(database.PrinterAPIKey{PrinterName: "HP LaserJet", IDImpresora: 1, APIKey: "K"})

	_ = q.SyncOnce(context.Background())
	if gotCantidad != 1000 {
		t.Errorf("cantidad_copias = %d; want 1000 (clamp)", gotCantidad)
	}
}

func TestQueue_SyncOnce_MapsColor(t *testing.T) {
	var gotTipo string
	q, db := newTestQueue(t, func(w http.ResponseWriter, r *http.Request) {
		var body api.ImpresionRequest
		_ = json.NewDecoder(r.Body).Decode(&body)
		gotTipo = body.TipoColorBN
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": map[string]any{"id_registro": 1}})
	})

	seedPrintJob(t, db, 600, "HP Color", "K", true)
	_ = q.SyncOnce(context.Background())
	if gotTipo != "Color" {
		t.Errorf("tipo_color_bn = %q; want Color", gotTipo)
	}

	seedPrintJob(t, db, 601, "HP BN", "K", false)
	_ = q.SyncOnce(context.Background())
	if gotTipo != "BN" {
		t.Errorf("tipo_color_bn = %q; want BN", gotTipo)
	}
}

func TestQueue_FlushPending_MaxAttempts(t *testing.T) {
	q, db := newTestQueue(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	})
	q.MaxAttempts = 0 // cualquier intento que supere 0 -> permanente
	q.API.SetMaxRetries(1)

	older := "2020-01-01 00:00:00"
	if err := db.EnqueueSync(database.SyncState{
		JobID: 700, PrinterName: "HP", ClientID: "u", NextAttempt: older,
	}); err != nil {
		t.Fatal(err)
	}
	// Incrementar attempts via upsert.
	if err := db.EnqueueSync(database.SyncState{
		JobID: 700, PrinterName: "HP", ClientID: "u", NextAttempt: older,
	}); err != nil {
		t.Fatal(err)
	}
	// Insertar el job (FlushPending hace findJob).
	_, _ = db.DB().Exec(`INSERT INTO print_jobs (job_id, printer_name, total_pages, completed_at, synced) VALUES (?, ?, ?, datetime('now','localtime'), 0)`,
		700, "HP", 1)

	_ = q.FlushPending(context.Background())

	var state int
	_ = db.DB().QueryRow(`SELECT state FROM sync_state WHERE job_id=700 AND printer_name='HP'`).Scan(&state)
	if state != 2 {
		t.Errorf("state = %d; want 2 (permanente)", state)
	}
}
