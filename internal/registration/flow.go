// Package registration implementa el flujo de vinculacion del
// cliente con el POS (paso 1-2) y la cola persistente de envio
// (paso 4) descrita en `Documentacion_ControlImpresoras.md` §3.4.
package registration

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log"
	"time"

	"controlImpresoras/internal/api"
	"controlImpresoras/internal/database"
	"controlImpresoras/internal/identity"
	"controlImpresoras/internal/spooler"
)

// PrinterSource devuelve las impresoras locales detectadas. Por
// defecto se usa spooler.EnumPrintersAll(); se puede sobreescribir
// en tests.
type PrinterSource func() ([]spooler.Printer, error)

// Flow orquesta el registro del dispositivo y de las impresoras.
type Flow struct {
	DB         *database.DB
	API        *api.Client
	BaseURL    string
	AppVersion string
	// PrinterSource opcional; si es nil se usa spooler.EnumPrintersAll().
	PrinterSource PrinterSource
}

// Result resume lo que hizo el flujo.
type Result struct {
	Dispositivo        *api.Dispositivo
	Impresoras         []api.Impresora
	DispositivoNuevo   bool
	ImpresorasNuevas   int
	ImpresorasReusadas int
}

// Run ejecuta el flujo completo (pasos 1 y 2). Es idempotente: si el
// dispositivo ya esta registrado, lo reutiliza; si las impresoras
// ya tienen api_key, las reutiliza.
func (f *Flow) Run(ctx context.Context) (*Result, error) {
	res := &Result{}

	// Paso 1 — Dispositivo
	disp, esNuevo, err := f.ensureDevice(ctx)
	if err != nil {
		return nil, fmt.Errorf("paso 1 (dispositivo): %w", err)
	}
	res.Dispositivo = disp
	res.DispositivoNuevo = esNuevo

	// Paso 2 — Impresoras
	imps, nuevos, reusados, err := f.registerPrinters(ctx, disp.IDDispositivo)
	if err != nil {
		return nil, fmt.Errorf("paso 2 (impresoras): %w", err)
	}
	res.Impresoras = imps
	res.ImpresorasNuevas = nuevos
	res.ImpresorasReusadas = reusados

	if err := f.DB.TouchClientIdentity(); err != nil {
		log.Printf("registration: no se pudo actualizar last_seen_at: %v", err)
	}

	return res, nil
}

// ensureDevice chequea client_identity. Si esta vacio, genera un UUID,
// junta la metadata del host, llama a registrar_dispositivo y guarda.
// Devuelve (dispositivo, fue_creado, error).
func (f *Flow) ensureDevice(ctx context.Context) (*api.Dispositivo, bool, error) {
	existing, ok, err := f.DB.GetClientIdentity()
	if err != nil {
		return nil, false, fmt.Errorf("leer client_identity: %w", err)
	}
	if ok && existing.APIToken != "" && existing.RemoteID > 0 {
		// Reusar identidad guardada; refrescar el token en el cliente
		// por si la URL cambio.
		f.API.SetBaseURL(existing.APIBaseURL)
		f.API.SetAPIToken(existing.APIToken)
		return &api.Dispositivo{
			IDDispositivo: existing.RemoteID,
			Token:         existing.APIToken,
			MacAddress:    existing.MACAddress,
			Existente:     true,
		}, false, nil
	}

	snap := identity.Collect()
	uid := newUUID()

	f.API.SetBaseURL(f.BaseURL)

	req := api.RegistrarDispositivoRequest{
		NombrePC:         snap.MachineName,
		UsuarioSO:        snap.CurrentUser,
		MacAddress:       snap.MACAddress,
		IPLocal:          snap.LocalIP,
		SistemaOperativo: snap.OSVersion,
	}
	if req.NombrePC == "" {
		req.NombrePC = "PC-Sin-Nombre"
	}

	disp, err := f.API.RegistrarDispositivo(ctx, req)
	if err != nil {
		return nil, false, err
	}

	ident := database.ClientIdentity{
		ClientUID:   uid,
		MachineName: req.NombrePC,
		OSVersion:   req.SistemaOperativo,
		AppVersion:  f.AppVersion,
		APIBaseURL:  f.BaseURL,
		APIToken:    disp.Token,
		RemoteID:    disp.IDDispositivo,
		MACAddress:  req.MacAddress,
		SyncStatus:  1,
	}
	if err := f.DB.SaveClientIdentity(ident); err != nil {
		return nil, false, fmt.Errorf("guardar client_identity: %w", err)
	}

	// Cargar el token en el cliente para requests subsiguientes.
	f.API.SetAPIToken(disp.Token)
	return disp, !disp.Existente, nil
}

// registerPrinters enumera impresoras del spooler y las da de alta
// en el servidor (idempotente por nombre). Devuelve (impresoras,
// nuevas, reusadas, error).
func (f *Flow) registerPrinters(ctx context.Context, idDispositivo int) ([]api.Impresora, int, int, error) {
	src := f.PrinterSource
	if src == nil {
		src = spooler.EnumPrintersAll
	}
	printers, err := src()
	if err != nil {
		return nil, 0, 0, fmt.Errorf("enumerar spooler: %w", err)
	}

	var out []api.Impresora
	nuevos, reusados := 0, 0

	for _, p := range printers {
		// Si ya tenemos api_key local, no la pedimos de nuevo.
		if cached, ok, _ := f.DB.GetPrinterAPIKey(p.Name); ok && cached.APIKey != "" {
			out = append(out, api.Impresora{
				IDImpresora: cached.IDImpresora,
				Nombre:      p.Name,
				Modelo:      p.DriverName,
				APIKey:      cached.APIKey,
				Activo:      1,
			})
			reusados++
			continue
		}

		req := api.RegistrarImpresoraRequest{
			Nombre:        p.Name,
			Modelo:        p.DriverName,
			IDDispositivo: idDispositivo,
		}
		if p.Network {
			// Solo sabemos la MAC para impresoras de red; las locales
			// no la exponen por EnumPrinters. Dejamos vacio y el
			// servidor hace upsert por nombre.
			req.MacAddress = ""
		}
		imp, err := f.API.RegistrarImpresoraCliente(ctx, req)
		if err != nil {
			log.Printf("registration: no se pudo registrar %q: %v", p.Name, err)
			continue
		}
		if err := f.DB.SavePrinterAPIKey(database.PrinterAPIKey{
			PrinterName: imp.Nombre,
			IDImpresora: imp.IDImpresora,
			APIKey:      imp.APIKey,
			Existente:   imp.Existente || imp.Activo == 1,
		}); err != nil {
			log.Printf("registration: no se pudo guardar api_key de %q: %v", p.Name, err)
		}
		out = append(out, *imp)
		if imp.Existente {
			reusados++
		} else {
			nuevos++
		}
	}

	return out, nuevos, reusados, nil
}

// IsRegistered devuelve true si el cliente ya esta vinculado al POS.
func (f *Flow) IsRegistered() (bool, error) {
	c, ok, err := f.DB.GetClientIdentity()
	if err != nil {
		return false, err
	}
	return ok && c.APIToken != "" && c.RemoteID > 0, nil
}

// StatusSnapshot devuelve un resumen del estado actual para el dashboard.
type StatusSnapshot struct {
	Registered    bool   `json:"registered"`
	RemoteID      int    `json:"remote_id,omitempty"`
	ClientUID     string `json:"client_uid,omitempty"`
	MachineName   string `json:"machine_name,omitempty"`
	OSVersion     string `json:"os_version,omitempty"`
	MACAddress    string `json:"mac_address,omitempty"`
	APIBaseURL    string `json:"api_base_url,omitempty"`
	SyncStatus    int    `json:"sync_status"`
	RegisteredAt  string `json:"registered_at,omitempty"`
	LastSeenAt    string `json:"last_seen_at,omitempty"`
	PendingSync   int    `json:"pending_sync"`
	PrintersCount int    `json:"printers_count"`
	DBPath        string `json:"db_path,omitempty"`
}

func (f *Flow) Status() (*StatusSnapshot, error) {
	c, ok, err := f.DB.GetClientIdentity()
	if err != nil {
		return nil, err
	}
	keys, _ := f.DB.ListPrinterAPIKeys()
	st := &StatusSnapshot{
		PrintersCount: len(keys),
		PendingSync:   f.DB.PendingSyncCount(),
	}
	if ok {
		st.Registered = true
		st.RemoteID = c.RemoteID
		st.ClientUID = c.ClientUID
		st.MachineName = c.MachineName
		st.OSVersion = c.OSVersion
		st.MACAddress = c.MACAddress
		st.APIBaseURL = c.APIBaseURL
		st.SyncStatus = c.SyncStatus
		st.RegisteredAt = c.RegisteredAt
		st.LastSeenAt = c.LastSeenAt
	}
	return st, nil
}

// newUUID genera un UUID v4 en formato canonico.
func newUUID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		// Fallback deterministico (no deberia fallar).
		ts := time.Now().UnixNano()
		for i := range b {
			b[i] = byte(ts >> (i * 4))
		}
	}
	b[6] = (b[6] & 0x0F) | 0x40 // version 4
	b[8] = (b[8] & 0x3F) | 0x80 // variant 10xx
	hex := hex.EncodeToString(b[:])
	return fmt.Sprintf("%s-%s-%s-%s-%s",
		hex[0:8], hex[8:12], hex[12:16], hex[16:20], hex[20:32])
}
