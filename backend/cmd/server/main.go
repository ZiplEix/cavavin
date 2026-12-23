package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"caveavin/backend/internal/api"
	"caveavin/backend/internal/lookup"
	"caveavin/backend/internal/notify"
	"caveavin/backend/internal/ota"
	"caveavin/backend/internal/scan"
	"caveavin/backend/internal/store"
)

func main() {
	port := flag.String("port", envOr("PORT", "8080"), "HTTP listen port")
	dbPath := flag.String("db", envOr("DB_PATH", "./cave.db"), "Path to SQLite database file")
	publicURL := flag.String("public-url", os.Getenv("PUBLIC_BASE_URL"), "Public base URL for QR scan and admin links")
	adminUser := flag.String("admin-user", envOr("ADMIN_USERNAME", "admin"), "Initial admin username (used only if no users exist)")
	adminDisplay := flag.String("admin-name", envOr("ADMIN_DISPLAY_NAME", "Baptiste"), "Initial admin display name")
	adminPass := flag.String("admin-password", os.Getenv("ADMIN_PASSWORD"), "Initial admin password")
	discordWebhook := flag.String("discord-webhook", os.Getenv("DISCORD_WEBHOOK_URL"), "Discord webhook URL for account requests")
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

	pass := strings.TrimSpace(*adminPass)
	usedDefaultPass := false
	if pass == "" {
		pass = "admin"
		usedDefaultPass = true
	}

	created, err := st.EnsureBootstrapAdmin(context.Background(), *adminUser, *adminDisplay, pass)
	if err != nil {
		log.Fatalf("failed to bootstrap admin user: %v", err)
	}
	if created {
		if usedDefaultPass {
			log.Printf("WARNING: created initial admin account %q with default password \"admin\" — change it immediately or set ADMIN_PASSWORD", *adminUser)
		} else {
			log.Printf("created initial admin account %q", *adminUser)
		}
	}

	releasesDir := filepath.Join(filepath.Dir(*dbPath), "releases")
	otaMgr, err := ota.NewManager(releasesDir)
	if err != nil {
		log.Fatalf("failed to init ota manager: %v", err)
	}

	lkp := lookup.NewService(st)
	scans := scan.NewManager()
	discord := notify.NewDiscordNotifier(*discordWebhook)
	handler := api.NewServer(st, lkp, scans, discord, otaMgr, *publicURL)

	srv := &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
	}

	go func() {
		log.Printf("cave-a-vin backend listening on %s (db=%s, discord_webhook=%v)", addr, *dbPath, discord.Enabled())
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
