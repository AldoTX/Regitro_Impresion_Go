package registration

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"controlImpresoras/internal/api"
	"controlImpresoras/internal/database"
	"controlImpresoras/internal/spooler"
)

func newTestFlow(t *testing.T, handler http.HandlerFunc) (*Flow, *database.DB, *atomic.Int32) {
	t.Helper()
	db, err := database.New(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("db.New: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)

	calls := &atomic.Int32{}
	wrapped := func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		handler(w, r)
	}
	srv2 := httptest.NewServer(http.HandlerFunc(wrapped))
	t.Cleanup(srv2.Close)

	apiClient := api.NewClient(srv2.URL, "")
	flow := &Flow{
		DB:         db,
		API:        apiClient,
		BaseURL:    srv2.URL,
		AppVersion: "test",
	}
	_ = srv
	return flow, db, calls
}

// TestFlow_AlreadyRegistered verifica que si ya hay identidad
// guardada, no se llama al servidor.
func TestFlow_AlreadyRegistered(t *testing.T) {
	dir := t.TempDir()
	db, err := database.New(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	if err := db.SaveClientIdentity(database.ClientIdentity{
		ClientUID:   "uid-1",
		MachineName: "PC-X",
		APIBaseURL:  "http://localhost",
		APIToken:    "tk-1",
		RemoteID:    5,
		MACAddress:  "AA:BB:CC:DD:EE:FF",
		SyncStatus:  1,
	}); err != nil {
		t.Fatal(err)
	}

	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
	}))
	defer srv.Close()

	apiClient := api.NewClient(srv.URL, "tk-1")
	flow := &Flow{DB: db, API: apiClient, BaseURL: srv.URL, AppVersion: "t"}

	// IsRegistered debe ser true.
	ok, err := flow.IsRegistered()
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		t.Error("IsRegistered = false; want true")
	}

	// Status no debe llamar al servidor.
	st, err := flow.Status()
	if err != nil {
		t.Fatal(err)
	}
	if !st.Registered {
		t.Error("Status.Registered = false")
	}
	if st.RemoteID != 5 {
		t.Errorf("Status.RemoteID = %d; want 5", st.RemoteID)
	}
	if atomic.LoadInt32(&calls) != 0 {
		t.Errorf("Status hizo %d llamadas HTTP; want 0", calls)
	}
}

// TestFlow_Run_RegistersDevice verifica el paso 1 (registro de
// dispositivo) cuando no hay identidad previa, con un PrinterSource
// inyectado (sin tocar el spooler real).
func TestFlow_Run_RegistersDevice(t *testing.T) {
	flow, db, calls := newTestFlow(t, func(w http.ResponseWriter, r *http.Request) {
		action := r.URL.Query().Get("action")
		switch action {
		case "registrar_dispositivo":
			var body api.RegistrarDispositivoRequest
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body.NombrePC == "" {
				t.Error("nombre_pc vacio")
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"data": map[string]any{
					"id_dispositivo": 100,
					"token":          "tk_new",
					"existente":      false,
					"mac_address":    body.MacAddress,
				},
			})
		case "registrar_impresora_cliente":
			var body api.RegistrarImpresoraRequest
			_ = json.NewDecoder(r.Body).Decode(&body)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"data": map[string]any{
					"id_impresora": 1,
					"nombre":       body.Nombre,
					"api_key":      "KEY-" + body.Nombre,
					"existente":    false,
				},
			})
		default:
			t.Errorf("accion inesperada: %q", action)
			w.WriteHeader(http.StatusInternalServerError)
		}
	})

	// Inyectar PrinterSource que devuelve una sola impresora.
	flow.PrinterSource = func() ([]spooler.Printer, error) {
		return []spooler.Printer{
			{Name: "HP LaserJet", DriverName: "HP Universal"},
		}, nil
	}

	_ = db
	res, err := flow.Run(context.Background())
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	if res.Dispositivo == nil {
		t.Fatal("Dispositivo nil")
	}
	if res.Dispositivo.IDDispositivo != 100 {
		t.Errorf("IDDispositivo = %d; want 100", res.Dispositivo.IDDispositivo)
	}
	if res.Dispositivo.Existente {
		t.Error("Existente = true; want false (primera vez)")
	}
	if len(res.Impresoras) != 1 {
		t.Errorf("impresoras = %d; want 1", len(res.Impresoras))
	}
	if res.ImpresorasNuevas != 1 {
		t.Errorf("nuevas = %d; want 1", res.ImpresorasNuevas)
	}
	if calls.Load() == 0 {
		t.Error("no se hicieron llamadas HTTP")
	}

	// Segunda corrida: reutiliza identidad y api_key, no debe llamar
	// al servidor para el dispositivo.
	callsBefore := calls.Load()
	flow.PrinterSource = func() ([]spooler.Printer, error) { return nil, nil }
	_, err = flow.Run(context.Background())
	if err != nil {
		t.Fatalf("segunda Run: %v", err)
	}
	if calls.Load() > callsBefore {
		t.Errorf("segunda Run llamo al servidor (%d -> %d); debio ser idempotente",
			callsBefore, calls.Load())
	}
}

// TestFlow_Run_ReusesExistingPrinter verifica que si una impresora
// ya tiene api_key local, no se llama al servidor para ella.
func TestFlow_Run_ReusesExistingPrinter(t *testing.T) {
	flow, db, _ := newTestFlow(t, func(w http.ResponseWriter, r *http.Request) {
		action := r.URL.Query().Get("action")
		if action == "registrar_impresora_cliente" {
			t.Errorf("no debio llamar a registrar_impresora_cliente; ya hay api_key local")
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"success": true,
			"data":    map[string]any{"id_dispositivo": 1, "token": "t", "existente": true},
		})
	})

	// Sembrar api_key local para la impresora.
	if err := db.SavePrinterAPIKey(database.PrinterAPIKey{
		PrinterName: "HP LaserJet",
		IDImpresora: 5,
		APIKey:      "KEY-PREEXISTENTE",
		Existente:   true,
	}); err != nil {
		t.Fatal(err)
	}
	// Identidad ya registrada.
	if err := db.SaveClientIdentity(database.ClientIdentity{
		ClientUID: "u", MachineName: "PC", APIBaseURL: "x", APIToken: "t",
		RemoteID: 1, MACAddress: "m", SyncStatus: 1,
	}); err != nil {
		t.Fatal(err)
	}

	flow.PrinterSource = func() ([]spooler.Printer, error) {
		return []spooler.Printer{{Name: "HP LaserJet"}}, nil
	}

	res, err := flow.Run(context.Background())
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.ImpresorasReusadas != 1 {
		t.Errorf("reusadas = %d; want 1", res.ImpresorasReusadas)
	}
}

// TestFlow_Status_NotRegistered verifica el estado antes del registro.
func TestFlow_Status_NotRegistered(t *testing.T) {
	flow, _, _ := newTestFlow(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("no se esperaba llamada HTTP, llego %s %s", r.Method, r.URL.Path)
	})

	st, err := flow.Status()
	if err != nil {
		t.Fatal(err)
	}
	if st.Registered {
		t.Error("Registered = true; want false")
	}
	if st.PrintersCount != 0 {
		t.Errorf("PrintersCount = %d; want 0", st.PrintersCount)
	}
}

// TestFlow_BuildURL_ActionEquals verifica que el query string tiene
// action=... (no action?...) — bug que aparecio en logs de produccion.
func TestFlow_BuildURL_ActionEquals(t *testing.T) {
	var seenAction string
	flow, _, _ := newTestFlow(t, func(w http.ResponseWriter, r *http.Request) {
		seenAction = r.URL.Query().Get("action")
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"success": true,
			"data":    map[string]any{"id_dispositivo": 1, "token": "t", "existente": false},
		})
	})

	_, _ = flow.Run(context.Background())

	if !strings.HasPrefix(seenAction, "registrar") {
		t.Errorf("action = %q; want empezar con 'registrar'", seenAction)
	}
}
