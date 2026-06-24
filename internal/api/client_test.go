package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// helper para armar un servidor PHP simulado.
func fakeServer(t *testing.T, handler http.HandlerFunc) (*httptest.Server, *Client) {
	t.Helper()
	srv := httptest.NewServer(handler)
	c := NewClient(srv.URL, "test-token-abc")
	t.Cleanup(srv.Close)
	return srv, c
}

func TestClient_Ping_OK(t *testing.T) {
	_, c := fakeServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("method = %s; want GET", r.Method)
		}
		if !strings.Contains(r.URL.RawQuery, "action=ping") {
			t.Errorf("query = %q; debe contener action=ping", r.URL.RawQuery)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"success": true,
			"data":    map[string]string{"status": "ok"},
		})
	})
	if err := c.Ping(context.Background()); err != nil {
		t.Fatalf("Ping: %v", err)
	}
}

func TestClient_RegistrarDispositivo_OK(t *testing.T) {
	_, c := fakeServer(t, func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.RawQuery, "action=registrar_dispositivo") {
			t.Errorf("query = %q; debe contener action=registrar_dispositivo", r.URL.RawQuery)
		}
		if r.Method != http.MethodPost {
			t.Errorf("method = %s; want POST", r.Method)
		}
		var body RegistrarDispositivoRequest
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode body: %v", err)
		}
		if body.MacAddress == "" {
			t.Error("body.mac_address vacio")
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"success": true,
			"data": map[string]any{
				"id_dispositivo": 42,
				"token":          "tk_xyz",
				"existente":      false,
				"mac_address":    body.MacAddress,
			},
		})
	})
	disp, err := c.RegistrarDispositivo(context.Background(), RegistrarDispositivoRequest{
		NombrePC:   "PC-Test",
		MacAddress: "AA:BB:CC:DD:EE:FF",
	})
	if err != nil {
		t.Fatalf("RegistrarDispositivo: %v", err)
	}
	if disp.IDDispositivo != 42 {
		t.Errorf("IDDispositivo = %d; want 42", disp.IDDispositivo)
	}
	if disp.Token != "tk_xyz" {
		t.Errorf("Token = %q; want tk_xyz", disp.Token)
	}
	if disp.Existente {
		t.Error("Existente = true; want false")
	}
}

func TestClient_ObtenerImpresoras_ArrayWrapped(t *testing.T) {
	_, c := fakeServer(t, func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.RawQuery, "action=obtener_impresoras") {
			t.Errorf("query = %q; debe contener action=obtener_impresoras", r.URL.RawQuery)
		}
		if r.Header.Get("Authorization") != "Bearer test-token-abc" {
			t.Errorf("Authorization = %q; want Bearer test-token-abc", r.Header.Get("Authorization"))
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"success": true,
			"data": []map[string]any{
				{"id_impresora": 1, "nombre": "HP LaserJet", "api_key": "KEY-1", "activo": 1, "modelo": "M404"},
				{"id_impresora": 2, "nombre": "Plotter", "api_key": "KEY-2", "activo": 1, "modelo": "HP DJ"},
			},
		})
	})
	imps, err := c.ObtenerImpresoras(context.Background())
	if err != nil {
		t.Fatalf("ObtenerImpresoras: %v", err)
	}
	if len(imps) != 2 {
		t.Fatalf("len = %d; want 2", len(imps))
	}
	if imps[0].Nombre != "HP LaserJet" || imps[0].APIKey != "KEY-1" {
		t.Errorf("imps[0] = %+v; want HP LaserJet/KEY-1", imps[0])
	}
	if imps[1].IDImpresora != 2 {
		t.Errorf("imps[1].IDImpresora = %d; want 2", imps[1].IDImpresora)
	}
}

func TestClient_RegistrarImpresoraCliente_OK(t *testing.T) {
	_, c := fakeServer(t, func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.RawQuery, "action=registrar_impresora_cliente") {
			t.Errorf("query = %q; debe contener action=registrar_impresora_cliente", r.URL.RawQuery)
		}
		var body RegistrarImpresoraRequest
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if body.IDDispositivo != 99 {
			t.Errorf("id_dispositivo = %d; want 99", body.IDDispositivo)
		}
		if body.Nombre == "" {
			t.Error("nombre vacio")
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"success": true,
			"data": map[string]any{
				"id_impresora": 7,
				"nombre":       body.Nombre,
				"api_key":      "KEY-7",
				"existente":    false,
			},
		})
	})
	imp, err := c.RegistrarImpresoraCliente(context.Background(), RegistrarImpresoraRequest{
		Nombre:        "Test Printer",
		IDDispositivo: 99,
	})
	if err != nil {
		t.Fatalf("RegistrarImpresoraCliente: %v", err)
	}
	if imp.APIKey != "KEY-7" {
		t.Errorf("APIKey = %q; want KEY-7", imp.APIKey)
	}
	if imp.Existente {
		t.Error("Existente = true; want false")
	}
}

func TestClient_RegistrarImpresoraCliente_Validations(t *testing.T) {
	c := NewClient("http://localhost", "")
	if _, err := c.RegistrarImpresoraCliente(context.Background(), RegistrarImpresoraRequest{
		Nombre: "x", // falta id_dispositivo
	}); err == nil {
		t.Error("id_dispositivo=0 debio fallar")
	}
	if _, err := c.RegistrarImpresoraCliente(context.Background(), RegistrarImpresoraRequest{
		IDDispositivo: 1, // falta nombre
	}); err == nil {
		t.Error("nombre vacio debio fallar")
	}
	if _, err := c.RegistrarImpresoraCliente(context.Background(), RegistrarImpresoraRequest{
		Nombre:        "  ",
		IDDispositivo: 1,
	}); err == nil {
		t.Error("nombre solo espacios debio fallar")
	}
}

func TestClient_RegistrarImpresion_OK(t *testing.T) {
	var gotAPIKey string
	var gotQueryAction string
	_, c := fakeServer(t, func(w http.ResponseWriter, r *http.Request) {
		gotAPIKey = r.URL.Query().Get("api_key")
		gotQueryAction = r.URL.Query().Get("action")
		var body ImpresionRequest
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if body.CantidadCopias != 5 {
			t.Errorf("cantidad_copias = %d; want 5", body.CantidadCopias)
		}
		if body.TipoColorBN != "Color" {
			t.Errorf("tipo_color_bn = %q; want Color", body.TipoColorBN)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"success": true,
			"data": map[string]any{
				"id_registro":     100,
				"id_dispositivo":  42,
				"id_impresora":    3,
				"impresora":       "HP LaserJet",
				"cantidad_copias": 5,
				"fecha_registro":  "2026-06-13 10:00:00",
			},
		})
	})
	resp, err := c.RegistrarImpresion(context.Background(), "KEY-123", ImpresionRequest{
		CantidadCopias: 5,
		TipoColorBN:    "Color",
	})
	if err != nil {
		t.Fatalf("RegistrarImpresion: %v", err)
	}
	if resp.IDRegistro != 100 {
		t.Errorf("IDRegistro = %d; want 100", resp.IDRegistro)
	}
	if gotAPIKey != "KEY-123" {
		t.Errorf("api_key recibido = %q; want KEY-123", gotAPIKey)
	}
	if gotQueryAction != "registrar_impresion" {
		t.Errorf("action recibido = %q; want registrar_impresion", gotQueryAction)
	}
}

func TestClient_RegistrarImpresion_4xx_NoRetry(t *testing.T) {
	attempts := 0
	_, c := fakeServer(t, func(w http.ResponseWriter, r *http.Request) {
		attempts++
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"success": false,
			"message": "impresora no encontrada",
		})
	})
	c.maxRetries = 3
	_, err := c.RegistrarImpresion(context.Background(), "BAD", ImpresionRequest{
		CantidadCopias: 1,
		TipoColorBN:    "BN",
	})
	if err == nil {
		t.Fatal("debió fallar con 400")
	}
	apiErr, ok := err.(*APIError)
	if !ok {
		t.Fatalf("error = %T; want *APIError", err)
	}
	if apiErr.StatusCode != 400 {
		t.Errorf("StatusCode = %d; want 400", apiErr.StatusCode)
	}
	if attempts != 1 {
		t.Errorf("attempts = %d; 4xx no debe reintentar (want 1)", attempts)
	}
}

func TestClient_RegistrarImpresion_5xx_Retries(t *testing.T) {
	attempts := 0
	_, c := fakeServer(t, func(w http.ResponseWriter, r *http.Request) {
		attempts++
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"success":false,"message":"server error"}`))
	})
	c.maxRetries = 3
	_, err := c.RegistrarImpresion(context.Background(), "KEY-1", ImpresionRequest{
		CantidadCopias: 1,
	})
	if err == nil {
		t.Fatal("debió fallar tras 3 intentos")
	}
	if attempts != 3 {
		t.Errorf("attempts = %d; want 3", attempts)
	}
}

func TestClient_BuildURL_Encodes(t *testing.T) {
	c := NewClient("http://example.com/api.php", "")
	// Privado; usamos RegistrarDispositivo que llama a buildURL.
	var seen string
	_, c2 := fakeServer(t, func(w http.ResponseWriter, r *http.Request) {
		seen = r.URL.RequestURI()
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": map[string]int{"id_dispositivo": 1}})
	})
	_ = c // para que el compilador no se queje
	_, _ = c2.RegistrarDispositivo(context.Background(), RegistrarDispositivoRequest{NombrePC: "x"})
	if !strings.Contains(seen, "action=registrar_dispositivo") {
		t.Errorf("RequestURI = %q; debe contener action=registrar_dispositivo (=, no ?)", seen)
	}
	if strings.Contains(seen, "action?") {
		t.Errorf("RequestURI = %q; contiene 'action?' (deberia ser 'action=')", seen)
	}
}

func TestClient_BaseURL_TrailingSlash(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"success": true})
	}))
	defer srv.Close()

	c := NewClient(srv.URL+"/", "") // con trailing slash
	if err := c.Ping(context.Background()); err != nil {
		t.Fatalf("Ping con trailing slash: %v", err)
	}
}

func TestClient_NewClientInsecure(t *testing.T) {
	c := NewClientInsecure("https://self-signed.example.com", "")
	if !c.InsecureSkipVerify {
		t.Error("InsecureSkipVerify = false; want true")
	}
	if c.HTTPClient.Transport == nil {
		t.Error("Transport nil")
	}
}
