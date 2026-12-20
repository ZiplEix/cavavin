package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"caveavin/backend/internal/api"
	"caveavin/backend/internal/lookup"
	"caveavin/backend/internal/model"
	"caveavin/backend/internal/notify"
	"caveavin/backend/internal/scan"
	"caveavin/backend/internal/store"
)

type testEnv struct {
	srv            *api.Server
	adminToken     string
	discordPayload string
}

func setupTestEnv(t *testing.T, offHandler http.HandlerFunc) *testEnv {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "test.db")
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	if _, err := st.EnsureBootstrapAdmin(context.Background(), "baptiste", "Baptiste", "secret123"); err != nil {
		t.Fatalf("bootstrap admin: %v", err)
	}

	lkp := lookup.NewService(st)
	if offHandler != nil {
		offSrv := httptest.NewServer(offHandler)
		t.Cleanup(offSrv.Close)
		lkp = lkp.WithBaseURL(offSrv.URL)
	}

	env := &testEnv{}
	discordSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		env.discordPayload = string(raw)
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(discordSrv.Close)

	env.srv = api.NewServer(st, lkp, scan.NewManager(), notify.NewDiscordNotifier(discordSrv.URL), "https://cave.example.test")
	env.adminToken = login(t, env.srv, "baptiste", "secret123")
	return env
}

func login(t *testing.T, srv *api.Server, username, password string) string {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"username": username, "password": password})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/auth/login", bytes.NewReader(body))
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("login failed (%d): %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	if resp.Token == "" {
		t.Fatalf("expected non-empty token")
	}
	return resp.Token
}

func authReq(method, path, token string, body io.Reader) *http.Request {
	req := httptest.NewRequest(method, path, body)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	return req
}

func TestMultiUserCellarIsolationAndAdmin(t *testing.T) {
	env := setupTestEnv(t, nil)

	// Unauthenticated access rejected
	rec := httptest.NewRecorder()
	env.srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/bottles", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", rec.Code)
	}

	// Admin creates family member "papa"
	rec = httptest.NewRecorder()
	env.srv.ServeHTTP(rec, authReq(http.MethodPost, "/api/admin/users", env.adminToken,
		strings.NewReader(`{"username":"papa","display_name":"Cave de Papa","password":"wine2026","role":"user"}`)))
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 creating user, got %d: %s", rec.Code, rec.Body.String())
	}
	papaToken := login(t, env.srv, "papa", "wine2026")

	// Non-admin blocked from /api/admin/users
	rec = httptest.NewRecorder()
	env.srv.ServeHTTP(rec, authReq(http.MethodGet, "/api/admin/users", papaToken, nil))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-admin, got %d", rec.Code)
	}

	// Admin adds a bottle to their own cellar
	vintage := 2020
	createBody, _ := json.Marshal(model.Bottle{
		Barcode:     "3254381012345",
		Name:        "Château Margaux",
		DisplayName: "Margaux (Noël)",
		Color:       model.ColorRed,
		Vintage:     &vintage,
		Quantity:    3,
	})
	rec = httptest.NewRecorder()
	env.srv.ServeHTTP(rec, authReq(http.MethodPost, "/api/bottles", env.adminToken, bytes.NewReader(createBody)))
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", rec.Code, rec.Body.String())
	}

	// Papa's cellar must be empty and cannot adjust admin's bottle
	rec = httptest.NewRecorder()
	env.srv.ServeHTTP(rec, authReq(http.MethodGet, "/api/bottles", papaToken, nil))
	var papaList struct {
		Bottles []model.Bottle `json:"bottles"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &papaList)
	if len(papaList.Bottles) != 0 {
		t.Fatalf("expected papa's cellar to be empty, got %d bottles", len(papaList.Bottles))
	}

	rec = httptest.NewRecorder()
	env.srv.ServeHTTP(rec, authReq(http.MethodPost, "/api/bottles/1/adjust", papaToken, strings.NewReader(`{"delta":-1}`)))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 when papa adjusts admin bottle, got %d", rec.Code)
	}
}

func TestAccountRequestTriggersDiscordWebhookAndAdminApproval(t *testing.T) {
	env := setupTestEnv(t, nil)

	rec := httptest.NewRecorder()
	env.srv.ServeHTTP(rec, httptest.NewRequest(
		http.MethodPost,
		"/api/account-requests",
		strings.NewReader(`{"name":"Julie","desired_username":"julie","message":"Pour ma cave !"}`),
	))
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 on account request, got %d: %s", rec.Code, rec.Body.String())
	}

	var saved model.AccountRequest
	_ = json.Unmarshal(rec.Body.Bytes(), &saved)
	if !saved.WebhookSent || saved.ID == 0 {
		t.Fatalf("expected webhook_sent=true, got %+v", saved)
	}
	if !strings.Contains(env.discordPayload, "Julie") || !strings.Contains(env.discordPayload, "https://cave.example.test/admin") {
		t.Fatalf("unexpected discord webhook payload: %s", env.discordPayload)
	}

	// Admin creates Julie's account linked to the request
	createPayload, _ := json.Marshal(map[string]any{
		"username":     "julie",
		"display_name": "Julie",
		"password":     "julie123",
		"role":         "user",
		"request_id":   saved.ID,
	})
	rec = httptest.NewRecorder()
	env.srv.ServeHTTP(rec, authReq(http.MethodPost, "/api/admin/users", env.adminToken, bytes.NewReader(createPayload)))
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 approving request, got %d: %s", rec.Code, rec.Body.String())
	}

	// Verify request status became approved
	rec = httptest.NewRecorder()
	env.srv.ServeHTTP(rec, authReq(http.MethodGet, "/api/admin/requests", env.adminToken, nil))
	if !strings.Contains(rec.Body.String(), `"status":"approved"`) {
		t.Fatalf("expected approved request status, got: %s", rec.Body.String())
	}
}

func TestScanSessionAndOpenFoodFactsCascade(t *testing.T) {
	env := setupTestEnv(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"status": 1,
			"product": {
				"product_name_fr": "Apremont Vin de Savoie",
				"brands": "Domaine des Alpes",
				"origins_fr": "Savoie, France",
				"categories_tags": ["en:wines", "en:white-wines"]
			}
		}`))
	})

	rec := httptest.NewRecorder()
	env.srv.ServeHTTP(rec, authReq(http.MethodPost, "/api/scan-sessions", env.adminToken, strings.NewReader(`{"mode":"add"}`)))
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	var sess scan.Session
	_ = json.Unmarshal(rec.Body.Bytes(), &sess)

	rec = httptest.NewRecorder()
	env.srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/scan-sessions/"+sess.ID+"/submit", strings.NewReader(`{"barcode":"3123456789012"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on submit, got %d: %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	env.srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/scan-sessions/"+sess.ID, nil))
	var updated scan.Session
	_ = json.Unmarshal(rec.Body.Bytes(), &updated)
	if updated.Status != scan.StatusScanned || updated.Lookup == nil || updated.Lookup.Name != "Apremont Vin de Savoie" {
		t.Fatalf("unexpected updated session: %+v", updated)
	}
}
