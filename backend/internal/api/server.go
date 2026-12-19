package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"caveavin/backend/internal/lookup"
	"caveavin/backend/internal/model"
	"caveavin/backend/internal/scan"
	"caveavin/backend/internal/store"
	"caveavin/backend/internal/web"
)

type Server struct {
	store         *store.SQLiteStore
	lookup        *lookup.Service
	scans         *scan.Manager
	publicBaseURL string
	mux           *http.ServeMux
}

func NewServer(st *store.SQLiteStore, lkp *lookup.Service, scans *scan.Manager, publicBaseURL string) *Server {
	s := &Server{
		store:         st,
		lookup:        lkp,
		scans:         scans,
		publicBaseURL: strings.TrimRight(strings.TrimSpace(publicBaseURL), "/"),
		mux:           http.NewServeMux(),
	}
	s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /health", s.handleHealth)

	s.mux.HandleFunc("GET /api/bottles", s.handleListBottles)
	s.mux.HandleFunc("POST /api/bottles", s.handleCreateBottle)
	s.mux.HandleFunc("GET /api/bottles/{id}", s.handleGetBottle)
	s.mux.HandleFunc("PUT /api/bottles/{id}", s.handleUpdateBottle)
	s.mux.HandleFunc("POST /api/bottles/{id}/adjust", s.handleAdjustQuantity)
	s.mux.HandleFunc("DELETE /api/bottles/{id}", s.handleDeleteBottle)

	s.mux.HandleFunc("GET /api/barcode/{ean}", s.handleBarcodeLookup)

	s.mux.HandleFunc("POST /api/scan-sessions", s.handleCreateScanSession)
	s.mux.HandleFunc("GET /api/scan-sessions/{id}", s.handleGetScanSession)
	s.mux.HandleFunc("POST /api/scan-sessions/{id}/submit", s.handleSubmitScan)

	s.mux.HandleFunc("GET /scan/{id}", s.handleScanPage)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status": "ok",
		"time":   time.Now().UTC().Format(time.RFC3339),
	})
}

func (s *Server) handleListBottles(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	inStockOnly := true
	if raw := q.Get("in_stock"); raw != "" {
		inStockOnly = raw != "false" && raw != "0"
	}

	bottles, err := s.store.ListBottles(r.Context(), model.BottleFilter{
		Query:       q.Get("q"),
		Color:       q.Get("color"),
		InStockOnly: inStockOnly,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	totalCount := 0
	for _, b := range bottles {
		totalCount += b.Quantity
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"bottles":       bottles,
		"total_bottles": totalCount,
		"total_refs":    len(bottles),
	})
}

func (s *Server) handleCreateBottle(w http.ResponseWriter, r *http.Request) {
	var req model.Bottle
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}

	created, err := s.store.CreateBottle(r.Context(), req)
	if err != nil {
		if errors.Is(err, store.ErrInvalidInput) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

func (s *Server) handleGetBottle(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	b, err := s.store.GetBottle(r.Context(), id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "bottle not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, b)
}

func (s *Server) handleUpdateBottle(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	var req model.Bottle
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	updated, err := s.store.UpdateBottle(r.Context(), id, req)
	if err != nil {
		switch {
		case errors.Is(err, store.ErrInvalidInput):
			writeError(w, http.StatusBadRequest, err.Error())
		case errors.Is(err, store.ErrNotFound):
			writeError(w, http.StatusNotFound, "bottle not found")
		default:
			writeError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleAdjustQuantity(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	var req struct {
		Delta int `json:"delta"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Delta == 0 {
		writeError(w, http.StatusBadRequest, "delta must be a non-zero integer")
		return
	}
	updated, err := s.store.AdjustQuantity(r.Context(), id, req.Delta)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "bottle not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleDeleteBottle(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	if err := s.store.DeleteBottle(r.Context(), id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "bottle not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleBarcodeLookup(w http.ResponseWriter, r *http.Request) {
	ean := strings.TrimSpace(r.PathValue("ean"))
	if ean == "" {
		writeError(w, http.StatusBadRequest, "barcode is required")
		return
	}
	res, err := s.lookup.Lookup(r.Context(), ean)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleCreateScanSession(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Mode string `json:"mode"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if req.Mode == "" {
		req.Mode = scan.ModeAdd
	}

	baseURL := s.resolvePublicBaseURL(r)
	sess, err := s.scans.Create(req.Mode, baseURL)
	if err != nil {
		if errors.Is(err, scan.ErrInvalidMode) {
			writeError(w, http.StatusBadRequest, "mode must be 'add' or 'remove'")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, sess)
}

func (s *Server) handleGetScanSession(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	sess, err := s.scans.Get(id)
	if err != nil {
		if errors.Is(err, scan.ErrSessionNotFound) || errors.Is(err, scan.ErrSessionExpired) {
			writeError(w, http.StatusNotFound, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, sess)
}

func (s *Server) handleSubmitScan(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req struct {
		Barcode string `json:"barcode"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	ean := strings.TrimSpace(req.Barcode)
	if ean == "" {
		writeError(w, http.StatusBadRequest, "barcode is required")
		return
	}

	if _, err := s.scans.Get(id); err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}

	lkp, err := s.lookup.Lookup(r.Context(), ean)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	sess, err := s.scans.Submit(id, ean, &lkp)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, sess)
}

func (s *Server) handleScanPage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(web.ScanPageHTML))
}

func (s *Server) resolvePublicBaseURL(r *http.Request) string {
	if s.publicBaseURL != "" {
		return s.publicBaseURL
	}
	scheme := "http"
	if proto := r.Header.Get("X-Forwarded-Proto"); proto != "" {
		scheme = strings.Split(proto, ",")[0]
	} else if r.TLS != nil {
		scheme = "https"
	}
	host := r.Header.Get("X-Forwarded-Host")
	if host == "" {
		host = r.Host
	}
	return scheme + "://" + host
}

func parseID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid bottle id")
		return 0, false
	}
	return id, true
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
