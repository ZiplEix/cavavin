package api_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"caveavin/backend/internal/api"
	"caveavin/backend/internal/lookup"
	"caveavin/backend/internal/model"
	"caveavin/backend/internal/scan"
	"caveavin/backend/internal/store"
)

func setupTestServer(t *testing.T, offHandler http.HandlerFunc) *api.Server {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "test.db")
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	lkp := lookup.NewService(st)
	if offHandler != nil {
		offSrv := httptest.NewServer(offHandler)
		t.Cleanup(offSrv.Close)
		lkp = lkp.WithBaseURL(offSrv.URL)
	}

	return api.NewServer(st, lkp, scan.NewManager(), "https://cave.example.test")
}

func TestBottleCRUDAndAdjust(t *testing.T) {
	srv := setupTestServer(t, nil)

	vintage := 2020
	createBody, _ := json.Marshal(model.Bottle{
		Barcode:     "3254381012345",
		Name:        "Château Margaux",
		DisplayName: "Margaux (Noël)",
		Producer:    "Château Margaux",
		Color:       model.ColorRed,
		Region:      "Bordeaux",
		Vintage:     &vintage,
		Quantity:    3,
		Location:    "Étagère 1",
		GiftedBy:    "Papa",
	})

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/bottles", bytes.NewReader(createBody))
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", rec.Code, rec.Body.String())
	}

	var created model.Bottle
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode created: %v", err)
	}
	if created.ID == 0 || created.EffectiveName() != "Margaux (Noël)" || created.Quantity != 3 {
		t.Fatalf("unexpected created bottle: %+v", created)
	}

	// Adjust -1
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/bottles/1/adjust", strings.NewReader(`{"delta":-1}`))
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on adjust, got %d: %s", rec.Code, rec.Body.String())
	}
	var adjusted model.Bottle
	_ = json.Unmarshal(rec.Body.Bytes(), &adjusted)
	if adjusted.Quantity != 2 {
		t.Fatalf("expected quantity 2, got %d", adjusted.Quantity)
	}

	// Search by gifted_by
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/bottles?q=Papa", nil)
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on list, got %d", rec.Code)
	}
	var listResp struct {
		Bottles      []model.Bottle `json:"bottles"`
		TotalBottles int            `json:"total_bottles"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &listResp)
	if len(listResp.Bottles) != 1 || listResp.TotalBottles != 2 {
		t.Fatalf("unexpected list response: %+v", listResp)
	}
}

func TestScanSessionAndOpenFoodFactsCascade(t *testing.T) {
	srv := setupTestServer(t, func(w http.ResponseWriter, r *http.Request) {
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

	// 1. Tablet creates scan session in add mode
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/scan-sessions", strings.NewReader(`{"mode":"add"}`))
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	var sess scan.Session
	_ = json.Unmarshal(rec.Body.Bytes(), &sess)
	if !strings.HasPrefix(sess.ScanURL, "https://cave.example.test/scan/") {
		t.Fatalf("unexpected scan url: %s", sess.ScanURL)
	}

	// 2. Phone opens web scanner page
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/scan/"+sess.ID, nil)
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "html5-qrcode") {
		t.Fatalf("expected scan html page, got %d", rec.Code)
	}

	// 3. Phone submits barcode -> triggers Open Food Facts lookup
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/scan-sessions/"+sess.ID+"/submit", strings.NewReader(`{"barcode":"3123456789012"}`))
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on submit, got %d: %s", rec.Code, rec.Body.String())
	}

	// 4. Tablet polls session and receives prefilled lookup data
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/scan-sessions/"+sess.ID, nil)
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on get session, got %d", rec.Code)
	}
	var updated scan.Session
	_ = json.Unmarshal(rec.Body.Bytes(), &updated)
	if updated.Status != scan.StatusScanned || updated.Lookup == nil {
		t.Fatalf("expected scanned session with lookup, got %+v", updated)
	}
	if updated.Lookup.Source != "openfoodfacts" || updated.Lookup.Name != "Apremont Vin de Savoie" || updated.Lookup.Color != model.ColorWhite {
		t.Fatalf("unexpected lookup payload: %+v", updated.Lookup)
	}
}
