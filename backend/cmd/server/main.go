package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"caveavin/backend/internal/api"
	"caveavin/backend/internal/lookup"
	"caveavin/backend/internal/scan"
	"caveavin/backend/internal/store"
)

func main() {
	port := flag.String("port", envOr("PORT", "8080"), "HTTP listen port")
	dbPath := flag.String("db", envOr("DB_PATH", "./cave.db"), "Path to SQLite database file")
	publicURL := flag.String("public-url", os.Getenv("PUBLIC_BASE_URL"), "Public base URL for QR scan links (optional)")
	flag.Parse()

	addr := os.Getenv("ADDR")
	if addr == "" {
		p := strings.TrimSpace(*port)
		if strings.HasPrefix(p, ":") {
			addr = p
		} else {
			addr = ":" + p
		}
	}

	st, err := store.Open(*dbPath)
	if err != nil {
		log.Fatalf("failed to open sqlite db: %v", err)
	}
	defer st.Close()

	lkp := lookup.NewService(st)
	scans := scan.NewManager()
	handler := api.NewServer(st, lkp, scans, *publicURL)

	srv := &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
	}

	go func() {
		log.Printf("cave-a-vin backend listening on %s (db=%s)", addr, *dbPath)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("server error: %v", err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
