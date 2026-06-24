package database

import (
	"path/filepath"
	"testing"
	"time"
)

func newTestDB(t *testing.T) *DB {
	t.Helper()
	dir := t.TempDir()
	db, err := New(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestMigrate_CreatesAllTables(t *testing.T) {
	db := newTestDB(t)

	tables := []string{
		"printers", "print_jobs", "settings",
		"client_identity", "printer_api_keys", "sync_state",
	}
	for _, table := range tables {
		var n int
		err := db.db.QueryRow(
			`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?`, table,
		).Scan(&n)
		if err != nil {
			t.Fatalf("query sqlite_master: %v", err)
		}
		if n != 1 {
			t.Errorf("tabla %s no creada (n=%d)", table, n)
		}
	}
}

func TestClientIdentity_CRUD(t *testing.T) {
	db := newTestDB(t)

	// Inicialmente vacio.
	c, ok, err := db.GetClientIdentity()
	if err != nil {
		t.Fatalf("Get inicial: %v", err)
	}
	if ok {
		t.Error("ok=true con DB vacia; want false")
	}
	if c != nil {
		t.Error("c != nil con DB vacia; want nil")
	}

	// Save.
	ident := ClientIdentity{
		ClientUID:   "uid-1234",
		MachineName: "PC-Test",
		OSVersion:   "Windows 11",
		AppVersion:  "1.0.0",
		APIBaseURL:  "https://example.com/api.php",
		APIToken:    "tk_abc",
		RemoteID:    42,
		MACAddress:  "AA:BB:CC:DD:EE:FF",
		SyncStatus:  1,
	}
	if err := db.SaveClientIdentity(ident); err != nil {
		t.Fatalf("SaveClientIdentity: %v", err)
	}

	// Read back.
	got, ok, err := db.GetClientIdentity()
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if !ok {
		t.Fatal("ok=false despues de Save")
	}
	if got.ClientUID != ident.ClientUID {
		t.Errorf("ClientUID = %q; want %q", got.ClientUID, ident.ClientUID)
	}
	if got.RemoteID != 42 {
		t.Errorf("RemoteID = %d; want 42", got.RemoteID)
	}
	if got.APIToken != "tk_abc" {
		t.Errorf("APIToken = %q; want tk_abc", got.APIToken)
	}

	// Update (mismo id, otros campos).
	ident.RemoteID = 99
	ident.APIToken = "tk_def"
	if err := db.SaveClientIdentity(ident); err != nil {
		t.Fatalf("SaveClientIdentity update: %v", err)
	}
	got, _, _ = db.GetClientIdentity()
	if got.RemoteID != 99 || got.APIToken != "tk_def" {
		t.Errorf("update no se aplicó: %+v", got)
	}

	// Touch (no debe fallar).
	if err := db.TouchClientIdentity(); err != nil {
		t.Errorf("TouchClientIdentity: %v", err)
	}
}

func TestClientIdentity_SingleRow(t *testing.T) {
	db := newTestDB(t)
	// Insertar dos veces: la segunda hace upsert en id=1.
	if err := db.SaveClientIdentity(ClientIdentity{
		ClientUID: "a", MachineName: "x", APIBaseURL: "u", APIToken: "t", MACAddress: "m",
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveClientIdentity(ClientIdentity{
		ClientUID: "b", MachineName: "y", APIBaseURL: "u", APIToken: "t", MACAddress: "m",
	}); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := db.db.QueryRow("SELECT COUNT(*) FROM client_identity").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Errorf("filas = %d; want 1 (single row constraint)", n)
	}
	if c, _, _ := db.GetClientIdentity(); c.ClientUID != "b" {
		t.Errorf("ClientUID = %q; want b (ultimo upsert)", c.ClientUID)
	}
}

func TestPrinterAPIKey_CRUD(t *testing.T) {
	db := newTestDB(t)

	// Inicialmente vacio.
	_, ok, _ := db.GetPrinterAPIKey("HP LaserJet")
	if ok {
		t.Error("ok=true con DB vacia")
	}

	// Save.
	p := PrinterAPIKey{
		PrinterName: "HP LaserJet",
		IDImpresora: 3,
		APIKey:      "KEY-3",
		Existente:   true,
	}
	if err := db.SavePrinterAPIKey(p); err != nil {
		t.Fatal(err)
	}
	got, ok, _ := db.GetPrinterAPIKey("HP LaserJet")
	if !ok {
		t.Fatal("ok=false despues de Save")
	}
	if got.APIKey != "KEY-3" || got.IDImpresora != 3 {
		t.Errorf("got = %+v; want KEY-3 / 3", got)
	}
	if !got.Existente {
		t.Error("Existente = false; want true")
	}

	// Update.
	p.APIKey = "KEY-3-NEW"
	if err := db.SavePrinterAPIKey(p); err != nil {
		t.Fatal(err)
	}
	got, _, _ = db.GetPrinterAPIKey("HP LaserJet")
	if got.APIKey != "KEY-3-NEW" {
		t.Errorf("update no se aplicó: %q", got.APIKey)
	}

	// List.
	keys, err := db.ListPrinterAPIKeys()
	if err != nil {
		t.Fatal(err)
	}
	if len(keys) != 1 {
		t.Errorf("List len = %d; want 1", len(keys))
	}
}

func TestSyncState_Queue(t *testing.T) {
	db := newTestDB(t)

	now := time.Now().Format("2006-01-02 15:04:05")
	older := time.Now().Add(-1 * time.Hour).Format("2006-01-02 15:04:05")

	// Encolar 2 items con next_attempt en el pasado.
	if err := db.EnqueueSync(SyncState{
		JobID: 1, PrinterName: "P1", ClientID: "uid", NextAttempt: older, State: 0,
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.EnqueueSync(SyncState{
		JobID: 2, PrinterName: "P2", ClientID: "uid", NextAttempt: older, State: 0,
	}); err != nil {
		t.Fatal(err)
	}
	// Y uno con next_attempt en el futuro (no debe salir).
	if err := db.EnqueueSync(SyncState{
		JobID: 3, PrinterName: "P3", ClientID: "uid",
		NextAttempt: time.Now().Add(1 * time.Hour).Format("2006-01-02 15:04:05"),
		State:       0,
	}); err != nil {
		t.Fatal(err)
	}

	pending, err := db.PendingSync(10)
	if err != nil {
		t.Fatal(err)
	}
	if len(pending) != 2 {
		t.Errorf("pending = %d; want 2", len(pending))
	}

	// PendingSyncCount
	if n := db.PendingSyncCount(); n != 3 {
		t.Errorf("PendingSyncCount = %d; want 3 (incluye el futuro)", n)
	}

	// Marcar uno como fallo.
	if err := db.MarkSyncFailed(1, "P1", "uid", "boom", now); err != nil {
		t.Fatal(err)
	}
	pending2, _ := db.PendingSync(10)
	if len(pending2) != 2 {
		t.Errorf("pending tras fail = %d; want 2 (sigue listo)", len(pending2))
	}

	// Marcar como success (elimina).
	if err := db.MarkSyncSuccess(1, "P1", "uid"); err != nil {
		t.Fatal(err)
	}
	pending3, _ := db.PendingSync(10)
	if len(pending3) != 1 {
		t.Errorf("pending tras success = %d; want 1 (P2)", len(pending3))
	}
}

func TestSyncState_Upsert_IncrementsAttempts(t *testing.T) {
	db := newTestDB(t)
	now := time.Now().Format("2006-01-02 15:04:05")
	older := time.Now().Add(-1 * time.Hour).Format("2006-01-02 15:04:05")

	// 1ra vez.
	if err := db.EnqueueSync(SyncState{JobID: 1, PrinterName: "P", ClientID: "u", NextAttempt: older}); err != nil {
		t.Fatal(err)
	}
	// 2da vez (mismo PK) - debe incrementar attempts.
	if err := db.EnqueueSync(SyncState{JobID: 1, PrinterName: "P", ClientID: "u", NextAttempt: now, LastError: "fail"}); err != nil {
		t.Fatal(err)
	}
	pending, _ := db.PendingSync(10)
	if len(pending) != 1 {
		t.Fatalf("pending = %d; want 1", len(pending))
	}
	if pending[0].Attempts < 1 {
		t.Errorf("Attempts = %d; want >= 1 tras upsert", pending[0].Attempts)
	}
	if pending[0].LastError != "fail" {
		t.Errorf("LastError = %q; want fail", pending[0].LastError)
	}
}

func TestMarkJobSynced(t *testing.T) {
	db := newTestDB(t)
	// Insertar un job manualmente.
	_, err := db.db.Exec(`INSERT INTO print_jobs (job_id, printer_name, total_pages, completed_at) VALUES (?, ?, ?, ?)`,
		1, "P1", 5, time.Now().Format("2006-01-02 15:04:05"))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.MarkJobSynced(1, "P1"); err != nil {
		t.Fatal(err)
	}
	var synced int
	_ = db.db.QueryRow("SELECT synced FROM print_jobs WHERE job_id=1").Scan(&synced)
	if synced != 1 {
		t.Errorf("synced = %d; want 1", synced)
	}
}

func TestPath(t *testing.T) {
	db := newTestDB(t)
	if db.Path() == "" {
		t.Error("Path() = vacio; want ruta del archivo")
	}
}

func TestHasClientIdentity_AfterDelete(t *testing.T) {
	db := newTestDB(t)

	has, err := db.HasClientIdentity()
	if err != nil {
		t.Fatal(err)
	}
	if has {
		t.Error("HasClientIdentity = true en DB vacia; want false")
	}

	if err := db.SaveClientIdentity(ClientIdentity{
		ClientUID: "u1", MachineName: "PC", APIBaseURL: "u", APIToken: "t",
		RemoteID: 7, MACAddress: "m", SyncStatus: 1,
	}); err != nil {
		t.Fatal(err)
	}
	has, _ = db.HasClientIdentity()
	if !has {
		t.Error("HasClientIdentity = false tras Save; want true")
	}

	n, err := db.DeleteClientIdentity()
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Errorf("DeleteClientIdentity = %d filas; want 1", n)
	}
	has, _ = db.HasClientIdentity()
	if has {
		t.Error("HasClientIdentity = true tras Delete; want false")
	}
}
