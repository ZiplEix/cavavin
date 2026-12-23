package api

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"caveavin/backend/internal/lookup"
	"caveavin/backend/internal/model"
	"caveavin/backend/internal/notify"
	"caveavin/backend/internal/ota"
	"caveavin/backend/internal/scan"
	"caveavin/backend/internal/store"
	"caveavin/backend/internal/web"
)

const (
	sessionCookieName = "cave_session"
	sessionTTL        = 365 * 24 * time.Hour
)

type ctxKey string

const userCtxKey ctxKey = "auth_user"

type Server struct {
	store         *store.SQLiteStore
	lookup        *lookup.Service
	scans         *scan.Manager
	discord       *notify.DiscordNotifier
	ota           *ota.Manager
	publicBaseURL string
	mux           *http.ServeMux
}

func NewServer(
	st *store.SQLiteStore,
	lkp *lookup.Service,
	scans *scan.Manager,
	discord *notify.DiscordNotifier,
	otaMgr *ota.Manager,
	publicBaseURL string,
) *Server {
	s := &Server{
		store:         st,
		lookup:        lkp,
		scans:         scans,
		discord:       discord,
		ota:           otaMgr,
		publicBaseURL: strings.TrimRight(strings.TrimSpace(publicBaseURL), "/"),
		mux:           http.NewServeMux(),
	}
	s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	// Health & Web pages
	s.mux.HandleFunc("GET /health", s.handleHealth)
	s.mux.HandleFunc("GET /{$}", s.handleAdminPage)
	s.mux.HandleFunc("GET /login", s.handleAdminPage)
	s.mux.HandleFunc("GET /admin", s.handleAdminPage)
	s.mux.HandleFunc("GET /scan/{id}", s.handleScanPage)

	// Public Auth, Account Request & OTA App Updates
	s.mux.HandleFunc("POST /api/auth/login", s.handleLogin)
	s.mux.HandleFunc("POST /api/account-requests", s.handleCreateAccountRequest)
	s.mux.HandleFunc("GET /api/app/latest", s.handleAppLatest)
	s.mux.HandleFunc("GET /api/app/latest.apk", s.handleAppDownloadAPK)

	// Authenticated Auth
	s.mux.Handle("GET /api/auth/me", s.requireAuth(s.handleMe))
	s.mux.Handle("POST /api/auth/logout", s.requireAuth(s.handleLogout))

	// Authenticated Cellar (isolated per user)
	s.mux.Handle("GET /api/bottles", s.requireAuth(s.handleListBottles))
	s.mux.Handle("POST /api/bottles", s.requireAuth(s.handleCreateBottle))
	s.mux.Handle("GET /api/bottles/{id}", s.requireAuth(s.handleGetBottle))
	s.mux.Handle("PUT /api/bottles/{id}", s.requireAuth(s.handleUpdateBottle))
	s.mux.Handle("POST /api/bottles/{id}/adjust", s.requireAuth(s.handleAdjustQuantity))
	s.mux.Handle("DELETE /api/bottles/{id}", s.requireAuth(s.handleDeleteBottle))
	s.mux.Handle("GET /api/barcode/{ean}", s.requireAuth(s.handleBarcodeLookup))

	// Scan sessions: create requires auth (binds user_id), get/submit are capability-scoped by random session id
	s.mux.Handle("POST /api/scan-sessions", s.requireAuth(s.handleCreateScanSession))
	s.mux.HandleFunc("GET /api/scan-sessions/{id}", s.handleGetScanSession)
	s.mux.HandleFunc("POST /api/scan-sessions/{id}/submit", s.handleSubmitScan)

	// Admin-only routes
	s.mux.Handle("GET /api/admin/users", s.requireAdmin(s.handleAdminListUsers))
	s.mux.Handle("POST /api/admin/users", s.requireAdmin(s.handleAdminCreateUser))
	s.mux.Handle("PUT /api/admin/users/{id}/password", s.requireAdmin(s.handleAdminUpdatePassword))
	s.mux.Handle("DELETE /api/admin/users/{id}", s.requireAdmin(s.handleAdminDeleteUser))
	s.mux.Handle("GET /api/admin/requests", s.requireAdmin(s.handleAdminListRequests))
	s.mux.Handle("POST /api/admin/requests/{id}/reject", s.requireAdmin(s.handleAdminRejectRequest))
	s.mux.Handle("POST /api/admin/app/release", s.requireAdmin(s.handleAdminUploadRelease))
}

// --- Middleware ---

func (s *Server) extractToken(r *http.Request) string {
	if auth := r.Header.Get("Authorization"); strings.HasPrefix(strings.ToLower(auth), "bearer ") {
		return strings.TrimSpace(auth[7:])
	}
	if c, err := r.Cookie(sessionCookieName); err == nil {
		return strings.TrimSpace(c.Value)
	}
	return ""
}

func (s *Server) requireAuth(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := s.extractToken(r)
		if token == "" {
			writeError(w, http.StatusUnauthorized, "authentification requise")
			return
		}
		user, err := s.store.GetUserByToken(r.Context(), token)
		if err != nil {
			writeError(w, http.StatusUnauthorized, "session invalide ou expirée")
			return
		}
		ctx := context.WithValue(r.Context(), userCtxKey, user)
		next(w, r.WithContext(ctx))
	})
}

func (s *Server) requireAdmin(next http.HandlerFunc) http.Handler {
	return s.requireAuth(func(w http.ResponseWriter, r *http.Request) {
		u := currentUser(r)
		if !u.IsAdmin() {
			writeError(w, http.StatusForbidden, "accès réservé à l'administrateur")
			return
		}
		next(w, r)
	})
}

func currentUser(r *http.Request) model.User {
	u, _ := r.Context().Value(userCtxKey).(model.User)
	return u
}

// --- Health & Pages ---

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status": "ok",
		"time":   time.Now().UTC().Format(time.RFC3339),
	})
}

func (s *Server) handleAdminPage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(web.AdminPageHTML))
}

func (s *Server) handleScanPage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(web.ScanPageHTML))
}

// --- Auth & Account Requests ---

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}

	user, err := s.store.Authenticate(r.Context(), req.Username, req.Password)
	if err != nil {
		if errors.Is(err, store.ErrUnauthorized) {
			writeError(w, http.StatusUnauthorized, "identifiant ou mot de passe incorrect")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	token, exp, err := s.store.CreateAuthSession(r.Context(), user.ID, sessionTTL)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    token,
		Path:     "/",
		Expires:  exp,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   strings.HasPrefix(s.resolvePublicBaseURL(r), "https://"),
	})

	writeJSON(w, http.StatusOK, map[string]any{
		"token": token,
		"user":  user,
	})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, currentUser(r))
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if token := s.extractToken(r); token != "" {
		_ = s.store.DeleteAuthSession(r.Context(), token)
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleCreateAccountRequest(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name            string `json:"name"`
		DesiredUsername string `json:"desired_username"`
		Message         string `json:"message"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		writeError(w, http.StatusBadRequest, "le nom est obligatoire")
		return
	}

	adminURL := s.resolvePublicBaseURL(r) + "/admin"
	webhookSent := false
	if s.discord != nil && s.discord.Enabled() {
		sent, err := s.discord.SendAccountRequest(r.Context(), notify.AccountRequestEvent{
			Name:            name,
			DesiredUsername: req.DesiredUsername,
			Message:         req.Message,
			AdminURL:        adminURL,
		})
		if err != nil {
			log.Printf("discord webhook error: %v", err)
		} else {
			webhookSent = sent
		}
	} else {
		log.Printf("account request received (DISCORD_WEBHOOK_URL not configured): name=%q desired=%q", name, req.DesiredUsername)
	}

	saved, err := s.store.CreateAccountRequest(r.Context(), name, req.DesiredUsername, req.Message, webhookSent)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, saved)
}

// --- Admin ---

func (s *Server) handleAdminListUsers(w http.ResponseWriter, r *http.Request) {
	users, err := s.store.ListUsers(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": users})
}

func (s *Server) handleAdminCreateUser(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username    string `json:"username"`
		DisplayName string `json:"display_name"`
		Password    string `json:"password"`
		Role        string `json:"role"`
		RequestID   int64  `json:"request_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}

	created, err := s.store.CreateUser(r.Context(), req.Username, req.DisplayName, req.Password, req.Role)
	if err != nil {
		switch {
		case errors.Is(err, store.ErrUsernameTaken):
			writeError(w, http.StatusConflict, "cet identifiant existe déjà")
		case errors.Is(err, store.ErrInvalidInput):
			writeError(w, http.StatusBadRequest, err.Error())
		default:
			writeError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}

	if req.RequestID > 0 {
		_ = s.store.UpdateAccountRequestStatus(r.Context(), req.RequestID, model.RequestStatusApproved)
	}

	writeJSON(w, http.StatusCreated, created)
}

func (s *Server) handleAdminUpdatePassword(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	var req struct {
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	if err := s.store.UpdateUserPassword(r.Context(), id, req.Password); err != nil {
		switch {
		case errors.Is(err, store.ErrInvalidInput):
			writeError(w, http.StatusBadRequest, err.Error())
		case errors.Is(err, store.ErrNotFound):
			writeError(w, http.StatusNotFound, "utilisateur introuvable")
		default:
			writeError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleAdminDeleteUser(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	if err := s.store.DeleteUser(r.Context(), id); err != nil {
		switch {
		case errors.Is(err, store.ErrCannotDeleteAdmin):
			writeError(w, http.StatusConflict, "impossible de supprimer le dernier administrateur")
		case errors.Is(err, store.ErrNotFound):
			writeError(w, http.StatusNotFound, "utilisateur introuvable")
		default:
			writeError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleAdminListRequests(w http.ResponseWriter, r *http.Request) {
	reqs, err := s.store.ListAccountRequests(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"requests": reqs})
}

func (s *Server) handleAdminRejectRequest(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	if err := s.store.UpdateAccountRequestStatus(r.Context(), id, model.RequestStatusRejected); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "demande introuvable")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// --- OTA App Releases ---

func (s *Server) handleAppLatest(w http.ResponseWriter, r *http.Request) {
	if s.ota == nil {
		writeError(w, http.StatusNotFound, "no release published")
		return
	}
	meta, err := s.ota.Latest()
	if err != nil {
		if errors.Is(err, ota.ErrNoRelease) {
			writeError(w, http.StatusNotFound, "no release published")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := *meta
	out.APKURL = s.resolvePublicBaseURL(r) + "/api/app/latest.apk"
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleAppDownloadAPK(w http.ResponseWriter, r *http.Request) {
	if s.ota == nil {
		writeError(w, http.StatusNotFound, "no release published")
		return
	}
	meta, err := s.ota.Latest()
	if err != nil {
		writeError(w, http.StatusNotFound, "no release published")
		return
	}
	filename := "caveavin-" + strings.ReplaceAll(meta.VersionName, " ", "_") + ".apk"
	w.Header().Set("Content-Type", "application/vnd.android.package-archive")
	w.Header().Set("Content-Disposition", `attachment; filename="`+filename+`"`)
	w.Header().Set("Cache-Control", "no-store")
	http.ServeFile(w, r, s.ota.APKPath())
}

func (s *Server) handleAdminUploadRelease(w http.ResponseWriter, r *http.Request) {
	if s.ota == nil {
		writeError(w, http.StatusInternalServerError, "OTA manager not configured")
		return
	}
	if err := r.ParseMultipartForm(105 << 20); err != nil {
		writeError(w, http.StatusBadRequest, "invalid multipart form: "+err.Error())
		return
	}

	versionCode, err := strconv.Atoi(strings.TrimSpace(r.FormValue("version_code")))
	if err != nil || versionCode <= 0 {
		writeError(w, http.StatusBadRequest, "version_code must be a positive integer")
		return
	}
	versionName := strings.TrimSpace(r.FormValue("version_name"))
	changelog := strings.TrimSpace(r.FormValue("changelog"))

	file, _, err := r.FormFile("apk")
	if err != nil {
		writeError(w, http.StatusBadRequest, "apk file field is required")
		return
	}
	defer file.Close()

	meta, err := s.ota.SaveRelease(versionCode, versionName, changelog, file)
	if err != nil {
		if errors.Is(err, ota.ErrInvalidInput) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := *meta
	out.APKURL = s.resolvePublicBaseURL(r) + "/api/app/latest.apk"
	writeJSON(w, http.StatusCreated, out)
}

// --- Bottles (scoped to current user) ---

func (s *Server) handleListBottles(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	q := r.URL.Query()
	inStockOnly := true
	if raw := q.Get("in_stock"); raw != "" {
		inStockOnly = raw != "false" && raw != "0"
	}

	var vintage *int
	if raw := strings.TrimSpace(q.Get("vintage")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil {
			vintage = &v
		}
	}
	readyToDrink := q.Get("ready") == "true" || q.Get("ready") == "1"

	bottles, err := s.store.ListBottles(r.Context(), u.ID, model.BottleFilter{
		Query:        q.Get("q"),
		Color:        q.Get("color"),
		Region:       q.Get("region"),
		Producer:     q.Get("producer"),
		Location:     q.Get("location"),
		GiftedBy:     q.Get("gifted_by"),
		Vintage:      vintage,
		ReadyToDrink: readyToDrink,
		InStockOnly:  inStockOnly,
		Sort:         q.Get("sort"),
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	availableFilters, err := s.store.ListAvailableFilters(r.Context(), u.ID, inStockOnly)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	totalCount := 0
	for _, b := range bottles {
		totalCount += b.Quantity
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"bottles":           bottles,
		"total_bottles":     totalCount,
		"total_refs":        len(bottles),
		"available_filters": availableFilters,
	})
}

func (s *Server) handleCreateBottle(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	var req model.Bottle
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}

	created, err := s.store.CreateBottle(r.Context(), u.ID, req)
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
	u := currentUser(r)
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	b, err := s.store.GetBottle(r.Context(), u.ID, id)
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
	u := currentUser(r)
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	var req model.Bottle
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	updated, err := s.store.UpdateBottle(r.Context(), u.ID, id, req)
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
	u := currentUser(r)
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
	updated, err := s.store.AdjustQuantity(r.Context(), u.ID, id, req.Delta)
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
	u := currentUser(r)
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	if err := s.store.DeleteBottle(r.Context(), u.ID, id); err != nil {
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
	u := currentUser(r)
	ean := strings.TrimSpace(r.PathValue("ean"))
	if ean == "" {
		writeError(w, http.StatusBadRequest, "barcode is required")
		return
	}
	res, err := s.lookup.Lookup(r.Context(), u.ID, ean)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// --- Scan Sessions ---

func (s *Server) handleCreateScanSession(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	var req struct {
		Mode string `json:"mode"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if req.Mode == "" {
		req.Mode = scan.ModeAdd
	}

	baseURL := s.resolvePublicBaseURL(r)
	sess, err := s.scans.Create(u.ID, req.Mode, baseURL)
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

	existingSess, err := s.scans.Get(id)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}

	lkp, err := s.lookup.Lookup(r.Context(), existingSess.UserID, ean)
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
		writeError(w, http.StatusBadRequest, "invalid id")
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
