package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

type DiscordNotifier struct {
	webhookURL string
	httpClient *http.Client
}

func NewDiscordNotifier(webhookURL string) *DiscordNotifier {
	return &DiscordNotifier{
		webhookURL: strings.TrimSpace(webhookURL),
		httpClient: &http.Client{Timeout: 5 * time.Second},
	}
}

func (d *DiscordNotifier) Enabled() bool {
	return d != nil && d.webhookURL != ""
}

type AccountRequestEvent struct {
	Name            string
	DesiredUsername string
	Message         string
	AdminURL        string
}

func (d *DiscordNotifier) SendAccountRequest(ctx context.Context, ev AccountRequestEvent) (bool, error) {
	if !d.Enabled() {
		return false, nil
	}

	desired := strings.TrimSpace(ev.DesiredUsername)
	if desired == "" {
		desired = "_(non précisé)_"
	} else {
		desired = "`" + desired + "`"
	}

	msg := strings.TrimSpace(ev.Message)
	if msg == "" {
		msg = "_(aucun message)_"
	}

	fields := []map[string]any{
		{"name": "Nom / Cave", "value": ev.Name, "inline": true},
		{"name": "Identifiant souhaité", "value": desired, "inline": true},
		{"name": "Message", "value": msg, "inline": false},
	}
	if ev.AdminURL != "" {
		fields = append(fields, map[string]any{
			"name":   "Créer le compte",
			"value":  fmt.Sprintf("[Ouvrir le dashboard admin](%s)", ev.AdminURL),
			"inline": false,
		})
	}

	payload := map[string]any{
		"username": "Cave à Vin",
		"embeds": []map[string]any{
			{
				"title":     "🍷 Nouvelle demande de compte",
				"color":     0xA8294A,
				"fields":    fields,
				"timestamp": time.Now().UTC().Format(time.RFC3339),
			},
		},
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return false, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, d.webhookURL, bytes.NewReader(body))
	if err != nil {
		return false, err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := d.httpClient.Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return false, fmt.Errorf("discord webhook returned HTTP %d", resp.StatusCode)
	}
	return true, nil
}
