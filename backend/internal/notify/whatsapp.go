package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

// graphAPIVersion is Meta's Graph API version. Meta ships a new one quarterly
// and deprecates old ones after roughly two years, so this is worth revisiting.
const graphAPIVersion = "v25.0"

// serviceWindow is how long WhatsApp allows free-form replies after the user's
// last inbound message. Outside it, only approved templates are delivered.
const serviceWindow = 24 * time.Hour

// WhatsApp sends via Meta's WhatsApp Cloud API.
//
// The 24-hour customer service window is the awkward part of this channel: a
// free-form message is only accepted within 24 hours of the user's last inbound
// message. Outside that window Meta rejects the send, so proactive alerts fall
// back to a pre-approved template. Templates are billed per message and their
// wording is fixed at approval time, which is why Alert carries separate Title
// and Detail fields to fill positional parameters.
type WhatsApp struct {
	PhoneNumberID string // the business number's id, not the number itself
	Recipient     string // destination in E.164 without '+', e.g. 9725...
	AccessToken   string

	// TemplateFor maps an alert kind to an approved template name. Kinds with
	// no entry fall back to DefaultTemplate.
	TemplateFor     map[AlertKind]string
	DefaultTemplate string
	TemplateLang    string
	// TemplateParams is how many body parameters the approved template expects
	// (0, 1 or 2). Meta rejects a mismatch, so this must match the template.
	TemplateParams int

	HTTPClient *http.Client

	mu          sync.RWMutex
	lastInbound time.Time
}

// WhatsAppConfig is the environment-driven configuration.
type WhatsAppConfig struct {
	PhoneNumberID   string
	Recipient       string
	AccessToken     string
	DefaultTemplate string
	TemplateLang    string
	TemplateParams  int
}

// WhatsAppFromEnv builds a WhatsApp notifier from environment variables.
// Returns ok=false when the required values are absent, so the caller can fall
// back to Noop rather than failing to start.
//
// Secrets are read from the environment and never persisted by this package.
func WhatsAppFromEnv() (*WhatsApp, bool) {
	cfg := WhatsAppConfig{
		PhoneNumberID:   os.Getenv("WHATSAPP_PHONE_NUMBER_ID"),
		Recipient:       strings.TrimPrefix(os.Getenv("WHATSAPP_RECIPIENT"), "+"),
		AccessToken:     os.Getenv("WHATSAPP_ACCESS_TOKEN"),
		DefaultTemplate: os.Getenv("WHATSAPP_TEMPLATE_NAME"),
		TemplateLang:    os.Getenv("WHATSAPP_TEMPLATE_LANG"),
		TemplateParams:  2,
	}
	if raw := os.Getenv("WHATSAPP_TEMPLATE_PARAMS"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n >= 0 && n <= 2 {
			cfg.TemplateParams = n
		}
	}
	if cfg.PhoneNumberID == "" || cfg.Recipient == "" || cfg.AccessToken == "" {
		return nil, false
	}
	if cfg.DefaultTemplate == "" {
		cfg.DefaultTemplate = "fpl_alert"
	}
	if cfg.TemplateLang == "" {
		cfg.TemplateLang = "en"
	}
	return NewWhatsApp(cfg), true
}

func NewWhatsApp(cfg WhatsAppConfig) *WhatsApp {
	return &WhatsApp{
		PhoneNumberID:   cfg.PhoneNumberID,
		Recipient:       cfg.Recipient,
		AccessToken:     cfg.AccessToken,
		DefaultTemplate: cfg.DefaultTemplate,
		TemplateLang:    cfg.TemplateLang,
		TemplateParams:  cfg.TemplateParams,
		TemplateFor:     map[AlertKind]string{},
		HTTPClient:      &http.Client{Timeout: 15 * time.Second},
	}
}

func (w *WhatsApp) Name() string { return "whatsapp" }

// NoteInbound records that the user messaged us, which opens the 24-hour
// window. The webhook calls this on every inbound message.
func (w *WhatsApp) NoteInbound(at time.Time) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if at.After(w.lastInbound) {
		w.lastInbound = at
	}
}

// LastInbound reports when the user last messaged, zero if never.
func (w *WhatsApp) LastInbound() time.Time {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.lastInbound
}

// CanSendFreeForm reports whether the service window is currently open.
func (w *WhatsApp) CanSendFreeForm(context.Context) bool {
	last := w.LastInbound()
	if last.IsZero() {
		return false
	}
	return time.Since(last) < serviceWindow
}

// SendText delivers a free-form message. It fails outside the service window —
// callers wanting guaranteed delivery should use SendAlert.
func (w *WhatsApp) SendText(ctx context.Context, body string) error {
	payload := map[string]any{
		"messaging_product": "whatsapp",
		"to":                w.Recipient,
		"type":              "text",
		"text":              map[string]any{"body": truncate(body, 4096), "preview_url": false},
	}
	return w.post(ctx, payload)
}

// SendAlert delivers a proactive notification, choosing free-form text when the
// window is open and an approved template when it is not.
func (w *WhatsApp) SendAlert(ctx context.Context, a Alert) error {
	if w.CanSendFreeForm(ctx) {
		return w.SendText(ctx, a.Text())
	}

	name := w.DefaultTemplate
	if t, ok := w.TemplateFor[a.Kind]; ok && t != "" {
		name = t
	}

	tmpl := map[string]any{
		"name":     name,
		"language": map[string]any{"code": w.TemplateLang},
	}

	// Meta rejects a components block whose parameter count does not match the
	// approved template exactly. Sample templates like hello_world take none,
	// so TemplateParams allows those to be used without a bogus body.
	//
	// Newlines, tabs and runs of 5+ spaces are also rejected inside a
	// parameter, hence the flattening in templateParam.
	if w.TemplateParams > 0 {
		params := []any{map[string]any{"type": "text", "text": templateParam(a.Title)}}
		if w.TemplateParams > 1 {
			params = append(params, map[string]any{"type": "text", "text": templateParam(a.Detail)})
		}
		tmpl["components"] = []any{map[string]any{"type": "body", "parameters": params}}
	}

	payload := map[string]any{
		"messaging_product": "whatsapp",
		"to":                w.Recipient,
		"type":              "template",
		"template":          tmpl,
	}
	if err := w.post(ctx, payload); err != nil {
		return fmt.Errorf("template %q: %w", name, err)
	}
	return nil
}

func (w *WhatsApp) post(ctx context.Context, payload map[string]any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal whatsapp payload: %w", err)
	}

	url := fmt.Sprintf("https://graph.facebook.com/%s/%s/messages", graphAPIVersion, w.PhoneNumberID)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+w.AccessToken)
	req.Header.Set("Content-Type", "application/json")

	client := w.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("whatsapp request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		// Meta returns a JSON error object; surface it since the messages are
		// specific and actionable (expired token, unapproved template, number
		// not opted in).
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return fmt.Errorf("whatsapp HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
	return nil
}

// templateParam flattens text to satisfy Meta's template parameter rules.
func templateParam(s string) string {
	s = strings.NewReplacer("\n", " ", "\t", " ", "\r", " ").Replace(s)
	for strings.Contains(s, "    ") {
		s = strings.ReplaceAll(s, "    ", " ")
	}
	s = strings.TrimSpace(s)
	if s == "" {
		s = "-"
	}
	return truncate(s, 900)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n-1] + "…"
}

// LogFailure reports a send error without taking down the caller. Notification
// delivery is best-effort: a failed alert must never break an import or a
// request.
func LogFailure(channel string, err error) {
	if err != nil {
		log.Printf("⚠️ %s notification failed: %v", channel, err)
	}
}
