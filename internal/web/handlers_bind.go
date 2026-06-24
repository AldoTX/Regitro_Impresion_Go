package web

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"time"
)

type bindResultJSON struct {
	Success         bool   `json:"success"`
	Message         string `json:"message"`
	RemoteID        int    `json:"remote_id,omitempty"`
	MacAddress      string `json:"mac_address,omitempty"`
	PrintersTotal   int    `json:"printers_total,omitempty"`
	PrintersNew     int    `json:"printers_new,omitempty"`
	PrintersReused  int    `json:"printers_reused,omitempty"`
	AlreadyExisted  bool   `json:"already_existed,omitempty"`
	Token           string `json:"token,omitempty"`
	Error           string `json:"error,omitempty"`
}

// handleBindStatus devuelve el estado actual de vinculacion con el POS.
// GET /api/bind/status
func (s *Server) handleBindStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if s.flow == nil {
		writeJSON(w, map[string]any{"registered": false, "reason": "flow no inicializado"})
		return
	}
	st, err := s.flow.Status()
	if err != nil {
		writeJSON(w, map[string]any{"error": err.Error()})
		return
	}
	// Adjuntar la ruta del archivo BD para que el dashboard pueda
	// mostrarla y ayudar a diagnosticar problemas de "vinculacion
	// perdida" cuando hay varios binarios.
	if s.db != nil {
		st.DBPath = s.db.Path()
	}
	writeJSON(w, st)
}

// handleBindRegister ejecuta el flujo de vinculacion bajo demanda.
// POST /api/bind/register[?force=true][?reset=true]
//   force=true  -> ignorar la vinculacion local y re-vincular (crea
//                  un NUEVO dispositivo en el POS; el anterior queda
//                  huerfano en el PHP).
//   reset=true  -> borra la fila de client_identity local antes de
//                  re-vincular (equivalente a -reset-bind en CLI).
func (s *Server) handleBindRegister(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if s.flow == nil {
		writeJSON(w, bindResultJSON{Success: false, Error: "flow no inicializado"})
		return
	}

	q := r.URL.Query()
	reset := q.Get("reset") == "true"
	// Por ahora `force` se trata igual que `reset` (borra local + re-vincula).
	// En el futuro, `force` podria permitir multiple vinculacion al MISMO
	// dispositivo (mismo uid) en el PHP.
	force := q.Get("force") == "true"

	if reset || force {
		log.Printf("bind: reset=%v force=%v solicitado; limpiando vinculacion local", reset, force)
		if s.db != nil {
			n, err := s.db.DeleteClientIdentity()
			if err != nil {
				log.Printf("bind: error borrando client_identity: %v", err)
			} else {
				log.Printf("bind: client_identity: %d fila(s) eliminada(s)", n)
			}
		}
	}

	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()

	res, err := s.flow.Run(ctx)
	if err != nil {
		log.Printf("bind: error: %v", err)
		writeJSON(w, bindResultJSON{Success: false, Error: err.Error()})
		return
	}
	writeJSON(w, bindResultJSON{
		Success:        true,
		Message:        "Vinculacion exitosa",
		RemoteID:       res.Dispositivo.IDDispositivo,
		MacAddress:     res.Dispositivo.MacAddress,
		PrintersTotal:  len(res.Impresoras),
		PrintersNew:    res.ImpresorasNuevas,
		PrintersReused: res.ImpresorasReusadas,
		AlreadyExisted: res.Dispositivo.Existente,
		Token:          maskToken(res.Dispositivo.Token),
	})
}

// handleBindPrinters lista las impresoras detectadas localmente y su
// estado de registro contra el POS.
// GET /api/bind/printers
func (s *Server) handleBindPrinters(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	local, err := s.db.GetAllPrinters()
	if err != nil {
		writeJSON(w, map[string]any{"error": err.Error()})
		return
	}
	keys, err := s.db.ListPrinterAPIKeys()
	if err != nil {
		writeJSON(w, map[string]any{"error": err.Error()})
		return
	}
	keyByName := make(map[string]bool, len(keys))
	for _, k := range keys {
		keyByName[k.PrinterName] = true
	}

	type row struct {
		Name      string `json:"name"`
		Driver    string `json:"driver"`
		Port      string `json:"port"`
		IsDefault bool   `json:"is_default"`
		Registered bool  `json:"registered"`
		IDImpresora int  `json:"id_impresora,omitempty"`
	}
	out := make([]row, 0, len(local))
	for _, p := range local {
		out = append(out, row{
			Name:       p.Name,
			Driver:     p.DriverName,
			Port:       p.PortName,
			IsDefault:  p.Default,
			Registered: keyByName[p.Name],
		})
	}
	// Para cada registrada, completar id_impresora
	for i := range out {
		for _, k := range keys {
			if k.PrinterName == out[i].Name {
				out[i].IDImpresora = k.IDImpresora
				break
			}
		}
	}
	writeJSON(w, out)
}

// handleBindTest hace ping al POS.
// POST /api/bind/test-connection
func (s *Server) handleBindTest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if s.api == nil {
		writeJSON(w, map[string]any{"ok": false, "error": "api client no configurado"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	err := s.api.Ping(ctx)
	if err != nil {
		writeJSON(w, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, map[string]any{"ok": true, "url": s.api.BaseURL})
}

func maskToken(t string) string {
	if len(t) <= 8 {
		return t
	}
	return t[:4] + "..." + t[len(t)-4:]
}

// keep json import alive when only used in build tags
var _ = json.Marshal
