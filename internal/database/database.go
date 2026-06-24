package database

import (
	"database/sql"
	"fmt"
	"os"
	"time"

	"controlImpresoras/internal/spooler"

	_ "modernc.org/sqlite"
)

type DB struct {
	db   *sql.DB
	path string
}

// Path devuelve la ruta del archivo SQLite subyacente. Util para
// diagnosticar problemas de "vinculacion perdida" entre instancias.
func (d *DB) Path() string { return d.path }

// DB expone el *sql.DB subyacente. Reservado para tests y consultas
// avanzadas; no usar en codigo de aplicacion.
func (d *DB) DB() *sql.DB { return d.db }

// DeleteClientIdentity elimina la fila de client_identity. Pensado para
// diagnostico: si la vinculacion quedo corrupta, el operador puede
// limpiar la BD local y re-vincular. Devuelve el numero de filas
// eliminadas.
func (d *DB) DeleteClientIdentity() (int64, error) {
	res, err := d.db.Exec("DELETE FROM client_identity WHERE id = 1")
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// HasClientIdentity devuelve true si existe la fila de vinculacion.
// Util para diagnosticar rapidamente sin leer todos los campos.
func (d *DB) HasClientIdentity() (bool, error) {
	var n int
	err := d.db.QueryRow("SELECT COUNT(*) FROM client_identity WHERE id = 1").Scan(&n)
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

func New(path string) (*DB, error) {
	// Detectar si el archivo es nuevo para emitir una advertencia.
	_, statErr := os.Stat(path)
	fileExisted := statErr == nil

	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open db: %w", err)
	}

	db.SetMaxOpenConns(1)
	db.SetConnMaxLifetime(0)

	if err := db.Ping(); err != nil {
		return nil, fmt.Errorf("ping db: %w", err)
	}

	d := &DB{db: db, path: path}
	if err := d.migrate(); err != nil {
		return nil, fmt.Errorf("migrate: %w", err)
	}

	if !fileExisted {
		fmt.Fprintf(os.Stderr,
			"[ADVERTENCIA] Se creo una nueva base de datos SQLite en %q. "+
				"Si esperabas mantener la vinculacion anterior, verifica que la ruta es correcta.\n",
			path)
	}
	return d, nil
}

func (d *DB) Close() error {
	return d.db.Close()
}

func (d *DB) migrate() error {
	schema := `
	CREATE TABLE IF NOT EXISTS printers (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		name TEXT NOT NULL UNIQUE,
		driver_name TEXT,
		port_name TEXT,
		location TEXT,
		comment TEXT,
		status INTEGER DEFAULT 0,
		attributes INTEGER DEFAULT 0,
		is_default INTEGER DEFAULT 0,
		is_network INTEGER DEFAULT 0,
		is_shared INTEGER DEFAULT 0,
		active_jobs INTEGER DEFAULT 0,
		created_at TEXT DEFAULT (datetime('now','localtime')),
		updated_at TEXT DEFAULT (datetime('now','localtime'))
	);

	CREATE TABLE IF NOT EXISTS print_jobs (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		job_id INTEGER NOT NULL,
		printer_name TEXT NOT NULL,
		machine_name TEXT,
		user_name TEXT,
		document_name TEXT,
		data_type TEXT,
		total_pages INTEGER DEFAULT 0,
		pages_printed INTEGER DEFAULT 0,
		size_bytes INTEGER DEFAULT 0,
		is_color INTEGER DEFAULT 0,
		status INTEGER DEFAULT 0,
		priority INTEGER DEFAULT 0,
		position INTEGER DEFAULT 0,
		submitted_at TEXT,
		completed_at TEXT,
		success INTEGER DEFAULT 0,
		cost REAL DEFAULT 0,
		currency TEXT DEFAULT 'USD',
		synced INTEGER DEFAULT 0,
		UNIQUE(job_id, printer_name)
	);

	CREATE INDEX IF NOT EXISTS idx_jobs_printer ON print_jobs(printer_name);
	CREATE INDEX IF NOT EXISTS idx_jobs_submitted ON print_jobs(submitted_at);
	CREATE INDEX IF NOT EXISTS idx_jobs_status ON print_jobs(success);
	CREATE INDEX IF NOT EXISTS idx_jobs_synced ON print_jobs(synced);

	CREATE TABLE IF NOT EXISTS settings (
		key TEXT PRIMARY KEY,
		value TEXT
	);

	CREATE TABLE IF NOT EXISTS client_identity (
		id              INTEGER PRIMARY KEY CHECK (id = 1),
		client_uid      TEXT    NOT NULL UNIQUE,
		machine_name    TEXT    NOT NULL,
		os_version      TEXT,
		app_version     TEXT,
		api_base_url    TEXT    NOT NULL,
		api_token       TEXT    NOT NULL,
		remote_id       INTEGER,
		mac_address     TEXT    NOT NULL,
		registered_at   TEXT    DEFAULT (datetime('now','localtime')),
		last_seen_at    TEXT    DEFAULT (datetime('now','localtime')),
		sync_status     INTEGER DEFAULT 0
	);

	CREATE TABLE IF NOT EXISTS printer_api_keys (
		printer_name   TEXT PRIMARY KEY,
		id_impresora   INTEGER NOT NULL,
		api_key        TEXT    NOT NULL,
		existente      INTEGER DEFAULT 0,
		registered_at  TEXT    DEFAULT (datetime('now','localtime')),
		updated_at     TEXT    DEFAULT (datetime('now','localtime'))
	);

	CREATE TABLE IF NOT EXISTS sync_state (
		job_id        INTEGER NOT NULL,
		printer_name  TEXT    NOT NULL,
		client_id     TEXT    NOT NULL,
		attempts      INTEGER DEFAULT 0,
		last_error    TEXT,
		last_attempt  TEXT,
		next_attempt  TEXT,
		state         INTEGER DEFAULT 0,
		PRIMARY KEY (job_id, printer_name, client_id)
	);

	CREATE INDEX IF NOT EXISTS idx_sync_pending ON sync_state(state, next_attempt);
	`
	_, err := d.db.Exec(schema)
	return err
}

func (d *DB) UpsertPrinter(p spooler.Printer) error {
	isDefault := 0
	if p.Default {
		isDefault = 1
	}
	isNetwork := 0
	if p.Network {
		isNetwork = 1
	}
	isShared := 0
	if p.Shared {
		isShared = 1
	}

	_, err := d.db.Exec(`
		INSERT INTO printers (name, driver_name, port_name, location, comment, status, attributes, is_default, is_network, is_shared, active_jobs, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, datetime('now','localtime'))
		ON CONFLICT(name) DO UPDATE SET
			driver_name=excluded.driver_name,
			port_name=excluded.port_name,
			location=excluded.location,
			comment=excluded.comment,
			status=excluded.status,
			attributes=excluded.attributes,
			is_default=excluded.is_default,
			is_network=excluded.is_network,
			is_shared=excluded.is_shared,
			active_jobs=excluded.active_jobs,
			updated_at=datetime('now','localtime')
	`, p.Name, p.DriverName, p.PortName, p.Location, p.Comment,
		p.Status, p.Attributes, isDefault, isNetwork, isShared, p.Jobs)
	return err
}

func (d *DB) GetPrinterNames() ([]string, error) {
	rows, err := d.db.Query("SELECT name FROM printers")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		names = append(names, name)
	}
	return names, rows.Err()
}

func (d *DB) DeletePrinter(name string) error {
	_, err := d.db.Exec("DELETE FROM printers WHERE name = ?", name)
	return err
}

func (d *DB) UpsertJob(job spooler.PrintJob) error {
	isColor := 0
	if job.Color {
		isColor = 1
	}

	_, err := d.db.Exec(`
		INSERT INTO print_jobs (job_id, printer_name, machine_name, user_name, document_name, data_type,
			total_pages, pages_printed, size_bytes, is_color, status, priority, position, submitted_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(job_id, printer_name) DO UPDATE SET
			machine_name=excluded.machine_name,
			user_name=excluded.user_name,
			document_name=excluded.document_name,
			data_type=excluded.data_type,
			total_pages=excluded.total_pages,
			pages_printed=excluded.pages_printed,
			size_bytes=excluded.size_bytes,
			is_color=excluded.is_color,
			status=excluded.status,
			priority=excluded.priority,
			position=excluded.position
	`, job.JobID, job.PrinterName, job.MachineName, job.UserName, job.Document,
		job.DataType, job.TotalPages, job.PagesPrinted, job.SizeBytes, isColor,
		job.Status, job.Priority, job.Position, job.Submitted.Format("2006-01-02 15:04:05"))
	return err
}

func (d *DB) GetJobIDs(printerName string) (map[uint32]bool, error) {
	rows, err := d.db.Query(
		"SELECT job_id FROM print_jobs WHERE printer_name = ? AND completed_at IS NULL",
		printerName,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	ids := make(map[uint32]bool)
	for rows.Next() {
		var id uint32
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids[id] = true
	}
	return ids, rows.Err()
}

func (d *DB) MarkJobCompleted(jobID uint32, printerName string, pagesPrinted uint32, sizeBytes uint32, success bool, cost float64, currency string) error {
	successInt := 0
	if success {
		successInt = 1
	}
	_, err := d.db.Exec(`
		UPDATE print_jobs SET
			completed_at = datetime('now','localtime'),
			pages_printed = ?,
			size_bytes = ?,
			success = ?,
			cost = ?,
			currency = ?
		WHERE job_id = ? AND printer_name = ?
	`, pagesPrinted, sizeBytes, successInt, cost, currency, jobID, printerName)
	return err
}

func (d *DB) GetAllPrinters() ([]spooler.Printer, error) {
	rows, err := d.db.Query(`
		SELECT name, driver_name, port_name, location, comment, status, attributes, is_default, is_network, is_shared, active_jobs
		FROM printers ORDER BY name
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var printers []spooler.Printer
	for rows.Next() {
		var p spooler.Printer
		var isDefault, isNetwork, isShared int
		if err := rows.Scan(&p.Name, &p.DriverName, &p.PortName, &p.Location, &p.Comment,
			&p.Status, &p.Attributes, &isDefault, &isNetwork, &isShared, &p.Jobs); err != nil {
			return nil, err
		}
		p.Default = isDefault != 0
		p.Network = isNetwork != 0
		p.Shared = isShared != 0
		printers = append(printers, p)
	}
	return printers, rows.Err()
}

func (d *DB) GetJobs() ([]StoredJob, error) {
	rows, err := d.db.Query(`
		SELECT j.job_id, j.printer_name, COALESCE(j.machine_name,''), COALESCE(j.user_name,''),
			COALESCE(j.document_name,''), COALESCE(j.data_type,''),
			j.total_pages, COALESCE(j.pages_printed,0), j.size_bytes, j.is_color,
			j.status, j.priority, j.position, COALESCE(j.submitted_at,''),
			COALESCE(j.completed_at,''), j.success, COALESCE(j.cost,0), COALESCE(j.currency,'USD')
		FROM print_jobs j
		ORDER BY COALESCE(j.completed_at, j.submitted_at) DESC
		LIMIT 500
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var jobs []StoredJob
	for rows.Next() {
		var j StoredJob
		if err := rows.Scan(&j.JobID, &j.PrinterName, &j.MachineName, &j.UserName,
			&j.Document, &j.DataType,
			&j.TotalPages, &j.PagesPrinted, &j.SizeBytes, &j.IsColor,
			&j.Status, &j.Priority, &j.Position,
			&j.SubmittedAt, &j.CompletedAt, &j.Success, &j.Cost, &j.Currency); err != nil {
			return nil, err
		}
		jobs = append(jobs, j)
	}
	return jobs, rows.Err()
}

type StoredJob struct {
	JobID        uint32  `json:"job_id"`
	PrinterName  string  `json:"printer_name"`
	MachineName  string  `json:"machine_name"`
	UserName     string  `json:"user_name"`
	Document     string  `json:"document"`
	DataType     string  `json:"data_type"`
	TotalPages   uint32  `json:"total_pages"`
	PagesPrinted uint32  `json:"pages_printed"`
	SizeBytes    uint32  `json:"size_bytes"`
	IsColor      int     `json:"is_color"`
	Status       uint32  `json:"status"`
	Priority     uint32  `json:"priority"`
	Position     uint32  `json:"position"`
	SubmittedAt  string  `json:"submitted_at"`
	CompletedAt  string  `json:"completed_at"`
	Success      int     `json:"success"`
	Cost         float64 `json:"cost"`
	Currency     string  `json:"currency"`
}

func (d *DB) GetStats() (*Stats, error) {
	s := &Stats{}

	d.db.QueryRow("SELECT COUNT(*) FROM print_jobs").Scan(&s.TotalJobs)
	d.db.QueryRow("SELECT COUNT(*) FROM print_jobs WHERE completed_at IS NULL").Scan(&s.ActiveJobs)
	d.db.QueryRow("SELECT COALESCE(SUM(total_pages),0) FROM print_jobs").Scan(&s.TotalPages)
	d.db.QueryRow("SELECT COALESCE(SUM(size_bytes),0) FROM print_jobs").Scan(&s.TotalBytes)
	d.db.QueryRow("SELECT COUNT(*) FROM print_jobs WHERE is_color = 1").Scan(&s.ColorJobs)
	d.db.QueryRow("SELECT COUNT(*) FROM print_jobs WHERE is_color = 0").Scan(&s.BWJobs)
	d.db.QueryRow("SELECT COUNT(*) FROM print_jobs WHERE success = 1").Scan(&s.SuccessJobs)
	d.db.QueryRow("SELECT COUNT(*) FROM print_jobs WHERE success = 0 AND completed_at IS NOT NULL").Scan(&s.FailedJobs)
	d.db.QueryRow("SELECT COUNT(*) FROM printers").Scan(&s.TotalPrinters)
	d.db.QueryRow("SELECT COALESCE(SUM(cost),0) FROM print_jobs WHERE cost > 0").Scan(&s.TotalCost)

	return s, nil
}

type Stats struct {
	TotalJobs     int64   `json:"total_jobs"`
	ActiveJobs    int64   `json:"active_jobs"`
	TotalPages    int64   `json:"total_pages"`
	TotalBytes    int64   `json:"total_bytes"`
	ColorJobs     int64   `json:"color_jobs"`
	BWJobs        int64   `json:"bw_jobs"`
	SuccessJobs   int64   `json:"success_jobs"`
	FailedJobs    int64   `json:"failed_jobs"`
	TotalPrinters int64   `json:"total_printers"`
	TotalCost     float64 `json:"total_cost"`
}

func (d *DB) GetJobsByDate() ([]DailyStats, error) {
	rows, err := d.db.Query(`
		SELECT date(submitted_at) as day,
			COUNT(*) as total,
			SUM(CASE WHEN is_color=1 THEN 1 ELSE 0 END) as color,
			SUM(CASE WHEN is_color=0 THEN 1 ELSE 0 END) as bw,
			SUM(total_pages) as pages,
			COALESCE(SUM(cost),0) as cost
		FROM print_jobs
		WHERE submitted_at IS NOT NULL
		GROUP BY day
		ORDER BY day DESC
		LIMIT 30
	`)
	if err != nil {
		return nil, fmt.Errorf("query daily stats: %w", err)
	}
	defer rows.Close()

	var stats []DailyStats
	for rows.Next() {
		var s DailyStats
		if err := rows.Scan(&s.Day, &s.Total, &s.Color, &s.BW, &s.Pages, &s.Cost); err != nil {
			return nil, err
		}
		stats = append(stats, s)
	}
	return stats, rows.Err()
}

type DailyStats struct {
	Day   string  `json:"day"`
	Total int64   `json:"total"`
	Color int64   `json:"color"`
	BW    int64   `json:"bw"`
	Pages int64   `json:"pages"`
	Cost  float64 `json:"cost"`
}

func (d *DB) CleanOldJobs(before time.Time) error {
	_, err := d.db.Exec("DELETE FROM print_jobs WHERE submitted_at < ?",
		before.Format("2006-01-02 15:04:05"))
	return err
}

func (d *DB) GetUnsyncedJobs() ([]StoredJob, error) {
	rows, err := d.db.Query(`
		SELECT j.job_id, j.printer_name, COALESCE(j.machine_name,''), COALESCE(j.user_name,''),
			COALESCE(j.document_name,''), COALESCE(j.data_type,''),
			j.total_pages, COALESCE(j.pages_printed,0), j.size_bytes, j.is_color,
			j.status, j.priority, j.position, COALESCE(j.submitted_at,''),
			COALESCE(j.completed_at,''), j.success, COALESCE(j.cost,0), COALESCE(j.currency,'USD')
		FROM print_jobs j
		WHERE synced = 0 AND completed_at IS NOT NULL
		ORDER BY submitted_at ASC
		LIMIT 100
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var jobs []StoredJob
	for rows.Next() {
		var j StoredJob
		if err := rows.Scan(&j.JobID, &j.PrinterName, &j.MachineName, &j.UserName,
			&j.Document, &j.DataType,
			&j.TotalPages, &j.PagesPrinted, &j.SizeBytes, &j.IsColor,
			&j.Status, &j.Priority, &j.Position,
			&j.SubmittedAt, &j.CompletedAt, &j.Success, &j.Cost, &j.Currency); err != nil {
			return nil, err
		}
		jobs = append(jobs, j)
	}
	return jobs, rows.Err()
}

func (d *DB) MarkJobSynced(jobID uint32, printerName string) error {
	_, err := d.db.Exec("UPDATE print_jobs SET synced = 1 WHERE job_id = ? AND printer_name = ?",
		jobID, printerName)
	return err
}

// ===== client_identity =====

type ClientIdentity struct {
	ClientUID     string
	MachineName   string
	OSVersion     string
	AppVersion    string
	APIBaseURL    string
	APIToken      string
	RemoteID      int
	MACAddress    string
	RegisteredAt  string
	LastSeenAt    string
	SyncStatus    int
}

func (d *DB) GetClientIdentity() (*ClientIdentity, bool, error) {
	row := d.db.QueryRow(`
		SELECT client_uid, machine_name, COALESCE(os_version,''), COALESCE(app_version,''),
		       api_base_url, api_token, COALESCE(remote_id,0), mac_address,
		       COALESCE(registered_at,''), COALESCE(last_seen_at,''), COALESCE(sync_status,0)
		FROM client_identity WHERE id = 1
	`)
	var c ClientIdentity
	err := row.Scan(&c.ClientUID, &c.MachineName, &c.OSVersion, &c.AppVersion,
		&c.APIBaseURL, &c.APIToken, &c.RemoteID, &c.MACAddress,
		&c.RegisteredAt, &c.LastSeenAt, &c.SyncStatus)
	if err == sql.ErrNoRows {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return &c, true, nil
}

func (d *DB) SaveClientIdentity(c ClientIdentity) error {
	_, err := d.db.Exec(`
		INSERT INTO client_identity (id, client_uid, machine_name, os_version, app_version,
		    api_base_url, api_token, remote_id, mac_address, sync_status, last_seen_at)
		VALUES (1, ?, ?, ?, ?, ?, ?, ?, ?, ?, datetime('now','localtime'))
		ON CONFLICT(id) DO UPDATE SET
		    client_uid    = excluded.client_uid,
		    machine_name  = excluded.machine_name,
		    os_version    = excluded.os_version,
		    app_version   = excluded.app_version,
		    api_base_url  = excluded.api_base_url,
		    api_token     = excluded.api_token,
		    remote_id     = excluded.remote_id,
		    mac_address   = excluded.mac_address,
		    sync_status   = excluded.sync_status,
		    last_seen_at  = datetime('now','localtime')
	`, c.ClientUID, c.MachineName, c.OSVersion, c.AppVersion,
		c.APIBaseURL, c.APIToken, c.RemoteID, c.MACAddress, c.SyncStatus)
	return err
}

func (d *DB) TouchClientIdentity() error {
	_, err := d.db.Exec(`UPDATE client_identity SET last_seen_at = datetime('now','localtime') WHERE id = 1`)
	return err
}

// ===== printer_api_keys =====

type PrinterAPIKey struct {
	PrinterName  string
	IDImpresora  int
	APIKey       string
	Existente    bool
	RegisteredAt string
	UpdatedAt    string
}

func (d *DB) GetPrinterAPIKey(printerName string) (*PrinterAPIKey, bool, error) {
	row := d.db.QueryRow(`
		SELECT printer_name, id_impresora, api_key, existente,
		       COALESCE(registered_at,''), COALESCE(updated_at,'')
		FROM printer_api_keys WHERE printer_name = ?
	`, printerName)
	var p PrinterAPIKey
	var existente int
	err := row.Scan(&p.PrinterName, &p.IDImpresora, &p.APIKey, &existente,
		&p.RegisteredAt, &p.UpdatedAt)
	if err == sql.ErrNoRows {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	p.Existente = existente != 0
	return &p, true, nil
}

func (d *DB) SavePrinterAPIKey(p PrinterAPIKey) error {
	existenteInt := 0
	if p.Existente {
		existenteInt = 1
	}
	_, err := d.db.Exec(`
		INSERT INTO printer_api_keys (printer_name, id_impresora, api_key, existente, updated_at)
		VALUES (?, ?, ?, ?, datetime('now','localtime'))
		ON CONFLICT(printer_name) DO UPDATE SET
		    id_impresora = excluded.id_impresora,
		    api_key      = excluded.api_key,
		    existente    = excluded.existente,
		    updated_at   = datetime('now','localtime')
	`, p.PrinterName, p.IDImpresora, p.APIKey, existenteInt)
	return err
}

func (d *DB) ListPrinterAPIKeys() ([]PrinterAPIKey, error) {
	rows, err := d.db.Query(`
		SELECT printer_name, id_impresora, api_key, existente,
		       COALESCE(registered_at,''), COALESCE(updated_at,'')
		FROM printer_api_keys ORDER BY printer_name
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []PrinterAPIKey
	for rows.Next() {
		var p PrinterAPIKey
		var existente int
		if err := rows.Scan(&p.PrinterName, &p.IDImpresora, &p.APIKey, &existente,
			&p.RegisteredAt, &p.UpdatedAt); err != nil {
			return nil, err
		}
		p.Existente = existente != 0
		out = append(out, p)
	}
	return out, rows.Err()
}

// ===== sync_state (cola persistente) =====

type SyncState struct {
	JobID       uint32
	PrinterName string
	ClientID    string
	Attempts    int
	LastError   string
	LastAttempt string
	NextAttempt string
	State       int
}

func (d *DB) EnqueueSync(s SyncState) error {
	if s.NextAttempt == "" {
		s.NextAttempt = time.Now().Format("2006-01-02 15:04:05")
	}
	_, err := d.db.Exec(`
		INSERT INTO sync_state (job_id, printer_name, client_id, attempts, last_error, last_attempt, next_attempt, state)
		VALUES (?, ?, ?, ?, ?, datetime('now','localtime'), ?, ?)
		ON CONFLICT(job_id, printer_name, client_id) DO UPDATE SET
		    attempts     = sync_state.attempts + 1,
		    last_error   = excluded.last_error,
		    last_attempt = datetime('now','localtime'),
		    next_attempt = excluded.next_attempt,
		    state        = excluded.state
	`, s.JobID, s.PrinterName, s.ClientID, s.Attempts, s.LastError, s.NextAttempt, s.State)
	return err
}

func (d *DB) PendingSync(limit int) ([]SyncState, error) {
	now := time.Now().Format("2006-01-02 15:04:05")
	rows, err := d.db.Query(`
		SELECT job_id, printer_name, client_id, attempts, COALESCE(last_error,''),
		       COALESCE(last_attempt,''), COALESCE(next_attempt,''), state
		FROM sync_state
		WHERE state = 0 AND next_attempt <= ?
		ORDER BY last_attempt ASC
		LIMIT ?
	`, now, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []SyncState
	for rows.Next() {
		var s SyncState
		if err := rows.Scan(&s.JobID, &s.PrinterName, &s.ClientID, &s.Attempts,
			&s.LastError, &s.LastAttempt, &s.NextAttempt, &s.State); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (d *DB) MarkSyncSuccess(jobID uint32, printerName, clientID string) error {
	_, err := d.db.Exec(`DELETE FROM sync_state WHERE job_id = ? AND printer_name = ? AND client_id = ?`,
		jobID, printerName, clientID)
	return err
}

func (d *DB) MarkSyncFailed(jobID uint32, printerName, clientID, errMsg, nextAttempt string) error {
	_, err := d.db.Exec(`
		UPDATE sync_state SET
		    attempts     = attempts + 1,
		    last_error   = ?,
		    last_attempt = datetime('now','localtime'),
		    next_attempt = ?
		WHERE job_id = ? AND printer_name = ? AND client_id = ?
	`, errMsg, nextAttempt, jobID, printerName, clientID)
	return err
}

func (d *DB) PendingSyncCount() int {
	var n int
	row := d.db.QueryRow(`SELECT COUNT(*) FROM sync_state WHERE state = 0`)
	_ = row.Scan(&n)
	return n
}

var _ spooler.DatabaseStore = (*DB)(nil)
