package web

import (
	"embed"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"sort"
	"time"

	"controlImpresoras/internal/api"
	"controlImpresoras/internal/database"
	"controlImpresoras/internal/pricing"
	"controlImpresoras/internal/registration"
)

//go:embed dashboard.html
var dashboardHTML embed.FS

type Server struct {
	db      *database.DB
	pricing *pricing.PricingRules
	flow    *registration.Flow
	api     *api.Client
	port    int
	srv     *http.Server
}

func NewServer(db *database.DB, pricingRules *pricing.PricingRules, flow *registration.Flow, apiClient *api.Client, port int) *Server {
	return &Server{
		db:      db,
		pricing: pricingRules,
		flow:    flow,
		api:     apiClient,
		port:    port,
	}
}

func (s *Server) Start() error {
	mux := http.NewServeMux()

	mux.HandleFunc("/", s.handleDashboard)
	mux.HandleFunc("/api/printers", s.handlePrinters)
	mux.HandleFunc("/api/jobs", s.handleJobs)
	mux.HandleFunc("/api/stats", s.handleStats)
	mux.HandleFunc("/api/daily", s.handleDaily)
	mux.HandleFunc("/api/pricing", s.handlePricing)
	mux.HandleFunc("/api/pricing/reload", s.handlePricingReload)

	// Endpoints de vinculacion con el POS (modo directo).
	mux.HandleFunc("/api/bind/status", s.handleBindStatus)
	mux.HandleFunc("/api/bind/register", s.handleBindRegister)
	mux.HandleFunc("/api/bind/printers", s.handleBindPrinters)
	mux.HandleFunc("/api/bind/test-connection", s.handleBindTest)

	handler := corsMiddleware(loggingMiddleware(mux))

	s.srv = &http.Server{
		Addr:    fmt.Sprintf(":%d", s.port),
		Handler: handler,
	}

	log.Printf("Web dashboard running at http://localhost:%d", s.port)
	return s.srv.ListenAndServe()
}

func (s *Server) Stop() error {
	if s.srv != nil {
		return s.srv.Close()
	}
	return nil
}

func (s *Server) handleDashboard(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	data, err := dashboardHTML.ReadFile("dashboard.html")
	if err != nil {
		http.Error(w, "Error loading dashboard", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write(data)
}

func (s *Server) handlePrinters(w http.ResponseWriter, r *http.Request) {
	printers, err := s.db.GetAllPrinters()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if printers == nil {
		writeJSON(w, []struct{}{})
		return
	}
	writeJSON(w, printers)
}

type printJobJSON struct {
	JobID        uint32  `json:"job_id"`
	PrinterName  string  `json:"printer_name"`
	MachineName  string  `json:"machine_name"`
	UserName     string  `json:"user_name"`
	Document     string  `json:"document"`
	DataType     string  `json:"data_type"`
	TotalPages   uint32  `json:"total_pages"`
	PagesPrinted uint32  `json:"pages_printed"`
	SizeBytes    uint32  `json:"size_bytes"`
	SizeKB       string  `json:"size_kb"`
	IsColor      bool    `json:"is_color"`
	Status       string  `json:"status"`
	SubmittedAt  string  `json:"submitted_at"`
	CompletedAt  string  `json:"completed_at"`
	Success      bool    `json:"success"`
	Cost         float64 `json:"cost"`
	Currency     string  `json:"currency"`
}

func jobStatusString(status uint32) string {
	if status == 0 {
		return "pending"
	}
	if status&JOB_STATUS_PRINTED != 0 {
		return "printed"
	}
	if status&JOB_STATUS_PRINTING != 0 {
		return "printing"
	}
	if status&JOB_STATUS_SPOOLING != 0 {
		return "spooling"
	}
	if status&JOB_STATUS_PAUSED != 0 {
		return "paused"
	}
	if status&JOB_STATUS_ERROR != 0 {
		return "error"
	}
	if status&JOB_STATUS_DELETED != 0 || status&JOB_STATUS_DELETING != 0 {
		return "deleted"
	}
	if status&JOB_STATUS_OFFLINE != 0 {
		return "offline"
	}
	if status&JOB_STATUS_PAPEROUT != 0 {
		return "paper_out"
	}
	return "unknown"
}

const (
	JOB_STATUS_PRINTED  = 0x00000080
	JOB_STATUS_PRINTING = 0x00000010
	JOB_STATUS_SPOOLING = 0x00000008
	JOB_STATUS_PAUSED   = 0x00000001
	JOB_STATUS_ERROR    = 0x00000002
	JOB_STATUS_DELETED  = 0x00000100
	JOB_STATUS_DELETING = 0x00000004
	JOB_STATUS_OFFLINE  = 0x00000020
	JOB_STATUS_PAPEROUT = 0x00000040
)

func (s *Server) handleJobs(w http.ResponseWriter, r *http.Request) {
	jobs, err := s.db.GetJobs()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	var result []printJobJSON
	for _, j := range jobs {
		sizeKB := ""
		if j.SizeBytes > 0 {
			kb := float64(j.SizeBytes) / 1024.0
			if kb >= 1024 {
				sizeKB = fmt.Sprintf("%.2f MB", kb/1024.0)
			} else {
				sizeKB = fmt.Sprintf("%.1f KB", kb)
			}
		}
		result = append(result, printJobJSON{
			JobID:        j.JobID,
			PrinterName:  j.PrinterName,
			MachineName:  j.MachineName,
			UserName:     j.UserName,
			Document:     j.Document,
			DataType:     j.DataType,
			TotalPages:   j.TotalPages,
			PagesPrinted: j.PagesPrinted,
			SizeBytes:    j.SizeBytes,
			SizeKB:       sizeKB,
			IsColor:      j.IsColor != 0,
			Status:       jobStatusString(j.Status),
			SubmittedAt:  j.SubmittedAt,
			CompletedAt:  j.CompletedAt,
			Success:      j.Success != 0,
			Cost:         j.Cost,
			Currency:     j.Currency,
		})
	}

	sort.Slice(result, func(i, j int) bool {
		return result[i].SubmittedAt > result[j].SubmittedAt
	})

	writeJSON(w, result)
}

func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	stats, err := s.db.GetStats()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, stats)
}

func (s *Server) handleDaily(w http.ResponseWriter, r *http.Request) {
	stats, err := s.db.GetJobsByDate()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if stats == nil {
		stats = make([]database.DailyStats, 0)
	}

	sort.Slice(stats, func(i, j int) bool {
		return stats[i].Day < stats[j].Day
	})

	writeJSON(w, stats)
}

func (s *Server) handlePricing(w http.ResponseWriter, r *http.Request) {
	if s.pricing == nil {
		writeJSON(w, map[string]interface{}{"error": "pricing not configured"})
		return
	}
	writeJSON(w, map[string]interface{}{
		"rules":         s.pricing.GetRules(),
		"default_bw":    s.pricing.DefaultBW,
		"default_color": s.pricing.DefaultColor,
		"currency":      s.pricing.GetCurrency(),
	})
}

func (s *Server) handlePricingReload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if s.pricing == nil {
		http.Error(w, "pricing not configured", http.StatusInternalServerError)
		return
	}
	if err := s.pricing.Reload(); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]string{"status": "reloaded"})
}

func writeJSON(w http.ResponseWriter, data interface{}) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	json.NewEncoder(w).Encode(data)
}

func corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusOK)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func loggingMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		elapsed := time.Since(start)
		if r.URL.Path != "/" {
			log.Printf("API %s %s - %v", r.Method, r.URL.Path, elapsed)
		}
	})
}
