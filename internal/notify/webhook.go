// Package notify posts event notifications to a single generic webhook.
package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"SigxorOperations/internal/storage"
)

// Notifier polls unnotified events and delivers them as JSON.
type Notifier struct {
	Events   *storage.EventStore
	Apps     *storage.AppStore
	Settings *storage.SettingStore
	Interval time.Duration
	Log      *slog.Logger

	client *http.Client
}

func New(events *storage.EventStore, apps *storage.AppStore, settings *storage.SettingStore, log *slog.Logger) *Notifier {
	return &Notifier{
		Events:   events,
		Apps:     apps,
		Settings: settings,
		Interval: 30 * time.Second,
		Log:      log,
		client:   &http.Client{Timeout: 10 * time.Second},
	}
}

func (n *Notifier) Run(ctx context.Context) {
	ticker := time.NewTicker(n.Interval)
	defer ticker.Stop()
	n.flush()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			n.flush()
		}
	}
}

type payload struct {
	Event  eventPayload `json:"event"`
	App    *appPayload  `json:"app,omitempty"`
	Source string       `json:"source"`
}

type eventPayload struct {
	ID        uint   `json:"id"`
	Kind      string `json:"kind"`
	Severity  string `json:"severity"`
	Title     string `json:"title"`
	Message   string `json:"message"`
	CreatedAt string `json:"createdAt"`
}

type appPayload struct {
	ID   uint   `json:"id"`
	Slug string `json:"slug"`
	Name string `json:"name"`
}

func (n *Notifier) flush() {
	url := strings.TrimSpace(n.Settings.GetDefault("webhook_url", ""))
	if url == "" || n.Settings.GetDefault("notify_enabled", "true") == "false" {
		return
	}
	minSev := n.Settings.GetDefault("notify_min_severity", storage.SeverityWarning)
	minRank := storage.SeverityRank(minSev)

	events, err := n.Events.Unnotified(50)
	if err != nil {
		n.Log.Error("notify: load events", "err", err)
		return
	}
	for _, ev := range events {
		if storage.SeverityRank(ev.Severity) < minRank {
			// Skip quietly so low-severity events don't clog the queue.
			if err := n.Events.MarkNotified(ev.ID); err != nil {
				n.Log.Error("notify: mark skipped", "event", ev.ID, "err", err)
			}
			continue
		}
		if err := n.send(url, ev); err != nil {
			n.Log.Warn("notify: webhook failed", "event", ev.ID, "err", err)
			if err := n.Events.MarkNotifyAttempt(ev.ID); err != nil {
				n.Log.Error("notify: mark attempt", "event", ev.ID, "err", err)
			}
			continue
		}
		if err := n.Events.MarkNotified(ev.ID); err != nil {
			n.Log.Error("notify: mark notified", "event", ev.ID, "err", err)
		}
	}
}

func (n *Notifier) send(url string, ev storage.Event) error {
	p := payload{
		Event: eventPayload{
			ID:        ev.ID,
			Kind:      ev.Kind,
			Severity:  ev.Severity,
			Title:     ev.Title,
			Message:   ev.Message,
			CreatedAt: ev.CreatedAt.UTC().Format(time.RFC3339),
		},
		Source: "sigxoroperations",
	}
	if ev.AppID != nil {
		if app, err := n.Apps.GetByID(*ev.AppID); err == nil {
			p.App = &appPayload{ID: app.ID, Slug: app.Slug, Name: app.Name}
		}
	}
	body, err := json.Marshal(p)
	if err != nil {
		return err
	}
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "sigxoroperations-notifier/1")
	resp, err := n.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return nil
	}
	// A 4xx means the receiver will never accept this payload; drop it rather
	// than retrying forever. 5xx is transient and gets retried.
	if resp.StatusCode >= 400 && resp.StatusCode < 500 {
		n.Log.Warn("notify: receiver rejected payload, dropping", "event", ev.ID, "status", resp.StatusCode)
		return nil
	}
	return fmt.Errorf("webhook returned %d", resp.StatusCode)
}
