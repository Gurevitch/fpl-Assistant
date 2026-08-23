package v1

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"bitbucket.org/Local/fpl-assistant/backend/internal/advice"
	"bitbucket.org/Local/fpl-assistant/backend/internal/ai"
	"bitbucket.org/Local/fpl-assistant/backend/internal/notify"
	"bitbucket.org/Local/fpl-assistant/backend/internal/repository"
)

// waWebhookPayload is the subset of Meta's webhook body we care about. Meta
// also delivers delivery/read receipts through the same endpoint, which arrive
// with a "statuses" array and no "messages" — those are ignored.
type waWebhookPayload struct {
	Object string `json:"object"`
	Entry  []struct {
		Changes []struct {
			Field string `json:"field"`
			Value struct {
				Messages []struct {
					From      string `json:"from"`
					ID        string `json:"id"`
					Timestamp string `json:"timestamp"`
					Type      string `json:"type"`
					Text      struct {
						Body string `json:"body"`
					} `json:"text"`
				} `json:"messages"`
			} `json:"value"`
		} `json:"changes"`
	} `json:"entry"`
}

// WhatsAppVerifyHandler answers Meta's subscription challenge.
//
// Meta calls this once when the webhook is registered, echoing back a challenge
// string if the verify token matches.
func WhatsAppVerifyHandler(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	want := os.Getenv("WHATSAPP_VERIFY_TOKEN")

	if want == "" {
		http.Error(w, "WHATSAPP_VERIFY_TOKEN is not set", http.StatusServiceUnavailable)
		return
	}
	if q.Get("hub.mode") != "subscribe" || q.Get("hub.verify_token") != want {
		http.Error(w, "verification failed", http.StatusForbidden)
		return
	}

	w.WriteHeader(http.StatusOK)
	w.Write([]byte(q.Get("hub.challenge")))
}

// WhatsAppWebhookHandler receives inbound messages and replies.
//
// Meta retries any webhook that does not return 200 quickly, so the reply is
// generated on a background goroutine and this handler acknowledges
// immediately. Duplicated retries are harmless because we ack fast.
func WhatsAppWebhookHandler(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		http.Error(w, "read body", http.StatusBadRequest)
		return
	}

	// Verify Meta's signature when an app secret is configured. Without this
	// anyone who discovers the URL could drive the bot and burn the AI quota.
	if secret := os.Getenv("WHATSAPP_APP_SECRET"); secret != "" {
		if !validSignature(secret, r.Header.Get("X-Hub-Signature-256"), body) {
			log.Printf("⚠️ whatsapp webhook: bad signature, rejecting")
			http.Error(w, "bad signature", http.StatusForbidden)
			return
		}
	}

	var p waWebhookPayload
	if err := json.Unmarshal(body, &p); err != nil {
		// Ack anyway — a parse failure is ours, and retries will not fix it.
		w.WriteHeader(http.StatusOK)
		return
	}

	// Acknowledge before doing any slow work.
	w.WriteHeader(http.StatusOK)

	for _, entry := range p.Entry {
		for _, ch := range entry.Changes {
			for _, m := range ch.Value.Messages {
				if m.Type != "text" || strings.TrimSpace(m.Text.Body) == "" {
					continue
				}
				handleInbound(m.From, m.Text.Body, parseWATimestamp(m.Timestamp))
			}
		}
	}
}

// handleInbound answers one message on a background goroutine.
func handleInbound(from, text string, at time.Time) {
	// Only the configured manager may drive the bot.
	want := strings.TrimPrefix(os.Getenv("WHATSAPP_RECIPIENT"), "+")
	if want != "" && from != want {
		log.Printf("⚠️ whatsapp: ignoring message from unexpected number %s", from)
		return
	}

	// Any inbound message opens the 24-hour free-form window.
	if wa, ok := Notifier.(*notify.WhatsApp); ok {
		wa.NoteInbound(at)
	}

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
		defer cancel()

		reply, err := answerQuestion(ctx, text)
		if err != nil {
			log.Printf("⚠️ whatsapp: could not answer %q: %v", text, err)
			reply = "Sorry — I couldn't work that out just now. " + err.Error()
		}
		notify.LogFailure(Notifier.Name(), Notifier.SendText(ctx, reply))
	}()
}

// answerQuestion builds squad context and asks the model.
//
// The squad analysis is passed as JSON so answers are grounded in the real
// team rather than generic FPL chat, and the prompt is explicit about the
// data_mode caveat so the model does not invent form that does not exist.
func answerQuestion(ctx context.Context, question string) (string, error) {
	entryID := configuredEntryID()

	var contextJSON string
	if entryID > 0 {
		if rec, err := advice.Build(repository.DB, entryID); err == nil {
			if b, err := json.Marshal(rec); err == nil {
				contextJSON = string(b)
			}
		} else {
			log.Printf("⚠️ whatsapp: no squad context available: %v", err)
		}
	}

	prompt := question
	if contextJSON != "" {
		prompt = fmt.Sprintf(
			"You are an FPL assistant replying over WhatsApp. Here is the manager's live squad "+
				"analysis as JSON:\n%s\n\n"+
				"Answer their question from this data. Be concise — a few short lines, no markdown "+
				"tables or headings, since this renders in a chat app. Respect the data_mode field: "+
				"if it is %q then no gameweeks have been played and you must not invent recent form. "+
				"If the data does not answer the question, say so plainly.\n\nQuestion: %s",
			contextJSON, advice.ModePreseason, question)
	}

	return ai.CallGemini(ctx, prompt)
}

// configuredEntryID reads the manager's FPL entry from the environment,
// falling back to whichever entry has been synced into the database.
func configuredEntryID() int {
	if raw := os.Getenv("FPL_ENTRY_ID"); raw != "" {
		if id, err := strconv.Atoi(raw); err == nil {
			return id
		}
	}
	var team struct{ EntryID int }
	if err := repository.DB.Table("user_teams").
		Select("entry_id").Where("entry_id > 0").
		Order("last_synced_at DESC").Limit(1).Scan(&team).Error; err == nil {
		return team.EntryID
	}
	return 0
}

// validSignature checks Meta's X-Hub-Signature-256 header.
func validSignature(secret, header string, body []byte) bool {
	const prefix = "sha256="
	if !strings.HasPrefix(header, prefix) {
		return false
	}
	want, err := hex.DecodeString(strings.TrimPrefix(header, prefix))
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return hmac.Equal(mac.Sum(nil), want)
}

func parseWATimestamp(s string) time.Time {
	if sec, err := strconv.ParseInt(s, 10, 64); err == nil {
		return time.Unix(sec, 0)
	}
	return time.Now()
}
