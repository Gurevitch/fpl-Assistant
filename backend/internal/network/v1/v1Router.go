package v1

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"bitbucket.org/Local/fpl-assistant/backend/internal/advice"
	"bitbucket.org/Local/fpl-assistant/backend/internal/ai"
	"bitbucket.org/Local/fpl-assistant/backend/internal/fplimporter"
	"bitbucket.org/Local/fpl-assistant/backend/internal/model"
	"bitbucket.org/Local/fpl-assistant/backend/internal/notify"
	"bitbucket.org/Local/fpl-assistant/backend/internal/repository"
	"github.com/go-chi/chi"
)

type askReq struct {
	Message string `json:"message"`
	// EntryID is optional. When supplied, the current squad advice is passed to
	// the model as context so questions like "who should I captain?" are
	// answered against the real squad rather than in the abstract.
	EntryID int `json:"entry_id"`
}

type syncReq struct {
	// Cookie is an optional FPL session cookie. It is only needed before a
	// gameweek deadline, when picks are not yet public. It is used for the
	// single outbound request and never stored.
	Cookie string `json:"cookie"`
}

// Notifier is the channel used to push alerts and replies. It defaults to a
// no-op so the app runs unconfigured; main replaces it when WhatsApp
// credentials are present.
var Notifier notify.Notifier = notify.Noop{}

func NewV1Router() chi.Router {
	r := chi.NewRouter()

	// WhatsApp webhook: GET is Meta's one-time subscription challenge, POST
	// carries inbound messages.
	r.Get("/whatsapp/webhook", WhatsAppVerifyHandler)
	r.Post("/whatsapp/webhook", WhatsAppWebhookHandler)
	r.Post("/whatsapp/test", WhatsAppTestHandler)

	r.Post("/admin/import-fpl", ImportFPLHandler)
	r.Post("/admin/import-live", ImportLiveHandler)
	r.Post("/ask-ai", AskAIHandler)

	r.Get("/players", GetAllPlayers)
	r.Get("/teams", GetAllTeams)
	r.Get("/fixtures", GetAllFixtures)
	r.Get("/gameweeks", GetAllGameweeks)

	r.Post("/entry/{id}/sync", SyncEntryHandler)
	r.Get("/entry/{id}", GetEntryHandler)
	r.Get("/entry/{id}/advice", AdviceHandler)
	r.Get("/entry/{id}/price-watch", PriceWatchHandler)

	r.Get("/differentials", DifferentialsHandler)

	// Projection accuracy: log before a deadline, settle after the gameweek,
	// then read the report.
	r.Post("/admin/log-projections/{id}", LogProjectionsHandler)
	r.Post("/admin/settle/{gw}", SettleProjectionsHandler)
	r.Get("/accuracy", AccuracyHandler)
	r.Get("/price-watch", PriceWatchHandler)

	return r
}

// DifferentialsHandler returns low-owned players who project to return points.
//
// Query params: max_own (percent, default 5), max_price (£m), position
// (GK/DEF/MID/FWD), min_starts (default 15), limit (default 15),
// entry (exclude a manager's existing squad).
func DifferentialsHandler(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	opts := advice.DifferentialOpts{
		MaxOwnership: floatParam(q.Get("max_own"), 5.0),
		MaxPrice:     floatParam(q.Get("max_price"), 0),
		Position:     strings.ToUpper(strings.TrimSpace(q.Get("position"))),
		MinStarts:    intParam(q.Get("min_starts"), 15),
		Limit:        intParam(q.Get("limit"), 15),
	}

	// Exclude players the manager already owns, so the list is actionable.
	if entryID := intParam(q.Get("entry"), 0); entryID > 0 {
		var team model.UserTeam
		if err := repository.DB.Where("entry_id = ?", entryID).First(&team).Error; err == nil {
			var picks []model.UserTeamPlayer
			repository.DB.Where("user_team_id = ?", team.ID).Find(&picks)
			for _, p := range picks {
				opts.ExcludeIDs = append(opts.ExcludeIDs, p.PlayerID)
			}
		}
	}

	picks, err := advice.FindDifferentials(repository.DB, opts)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"count": len(picks), "differentials": picks})
}

// PriceWatchHandler reports price pressure, optionally scoped to one squad.
func PriceWatchHandler(w http.ResponseWriter, r *http.Request) {
	entryID := 0
	if raw := chi.URLParam(r, "id"); raw != "" {
		entryID = intParam(raw, 0)
	}

	deadlines, err := fplimporter.LoadPriceChangeDeadlines(repository.DB)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	rep, err := advice.BuildPriceReport(repository.DB, entryID, deadlines)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

// WhatsAppTestHandler sends a test message so the setup can be verified
// without waiting for a real alert.
func WhatsAppTestHandler(w http.ResponseWriter, r *http.Request) {
	if Notifier.Name() == "noop" {
		http.Error(w, "no notification channel configured — set WHATSAPP_PHONE_NUMBER_ID, "+
			"WHATSAPP_RECIPIENT and WHATSAPP_ACCESS_TOKEN", http.StatusServiceUnavailable)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()

	alert := notify.Alert{
		Kind:   notify.KindGeneral,
		Title:  "✅ FPL Assistant connected",
		Detail: "Alerts will arrive here. Reply with a question any time.",
	}
	if err := Notifier.SendAlert(ctx, alert); err != nil {
		http.Error(w, "send failed: "+err.Error(), http.StatusBadGateway)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":           "sent",
		"channel":          Notifier.Name(),
		"free_form_window": Notifier.CanSendFreeForm(ctx),
	})
}

// LogProjectionsHandler records the current projections for a manager's squad
// so they can be scored after the gameweek.
func LogProjectionsHandler(w http.ResponseWriter, r *http.Request) {
	entryID, err := entryIDParam(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	rec, err := advice.Build(repository.DB, entryID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	n, err := advice.LogProjections(repository.DB, rec)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"logged": n, "gameweek": rec.Gameweek, "data_mode": rec.DataMode,
	})
}

// SettleProjectionsHandler scores logged projections for a played gameweek.
func SettleProjectionsHandler(w http.ResponseWriter, r *http.Request) {
	gw := intParam(chi.URLParam(r, "gw"), 0)
	if gw <= 0 {
		http.Error(w, "invalid gameweek", http.StatusBadRequest)
		return
	}
	// Pull the gameweek's returns first, otherwise there is nothing to settle against.
	if _, err := fplimporter.ImportLiveGameweek(r.Context(), repository.DB, gw); err != nil {
		log.Printf("⚠️ live import for gw%d failed: %v", gw, err)
	}
	n, err := advice.SettleProjections(repository.DB, gw)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"settled": n, "gameweek": gw})
}

// AccuracyHandler reports how well the projections have held up. Pass
// ?event=N to scope it to one gameweek.
func AccuracyHandler(w http.ResponseWriter, r *http.Request) {
	rep, err := advice.BuildAccuracyReport(repository.DB, intParam(r.URL.Query().Get("event"), 0))
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

func floatParam(raw string, def float64) float64 {
	if raw == "" {
		return def
	}
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return def
	}
	return v
}

func intParam(raw string, def int) int {
	if raw == "" {
		return def
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return def
	}
	return v
}

func ImportFPLHandler(w http.ResponseWriter, r *http.Request) {
	ctx := context.Background()

	if err := fplimporter.ImportFPLData(ctx); err != nil {
		log.Printf("❌ Import failed: %v", err)
		http.Error(w, "Failed to import FPL data", http.StatusInternalServerError)
		return
	}

	// Pull per-gameweek returns too, so recent-form advice has something to
	// read. This is a no-op before the season starts.
	if err := fplimporter.ImportLiveForCurrentSeason(ctx); err != nil {
		log.Printf("⚠️ Live gameweek import failed: %v", err)
	}

	w.WriteHeader(http.StatusOK)
	w.Write([]byte("✅ FPL data imported successfully."))
}

func ImportLiveHandler(w http.ResponseWriter, r *http.Request) {
	if err := fplimporter.ImportLiveForCurrentSeason(r.Context()); err != nil {
		http.Error(w, "Failed to import gameweek data: "+err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func GetAllPlayers(w http.ResponseWriter, r *http.Request) {
	var players []model.Player
	if err := repository.DB.Find(&players).Error; err != nil {
		http.Error(w, "Failed to fetch players", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, players)
}

func GetAllTeams(w http.ResponseWriter, r *http.Request) {
	var teams []model.Team
	if err := repository.DB.Find(&teams).Error; err != nil {
		http.Error(w, "Failed to fetch teams", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, teams)
}

func GetAllFixtures(w http.ResponseWriter, r *http.Request) {
	var fixtures []model.Fixture
	if err := repository.DB.Find(&fixtures).Error; err != nil {
		http.Error(w, "Failed to fetch fixtures", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, fixtures)
}

func GetAllGameweeks(w http.ResponseWriter, r *http.Request) {
	var gws []model.Gameweek
	if err := repository.DB.Order("id ASC").Find(&gws).Error; err != nil {
		http.Error(w, "Failed to fetch gameweeks", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, gws)
}

// SyncEntryHandler pulls a manager's squad from FPL into the local database.
func SyncEntryHandler(w http.ResponseWriter, r *http.Request) {
	entryID, err := entryIDParam(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	var body syncReq
	// A body is optional; ignore decode errors on an empty request.
	_ = json.NewDecoder(r.Body).Decode(&body)

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	team, err := fplimporter.ImportEntry(ctx, entryID, strings.TrimSpace(body.Cookie))
	if errors.Is(err, fplimporter.ErrNotAvailableYet) {
		writeJSON(w, http.StatusAccepted, map[string]any{
			"entry_id": entryID,
			"team":     team,
			"status":   "profile_only",
			"message": "Your profile was synced, but FPL does not publish squad picks until the " +
				"gameweek deadline has passed. Either wait for the deadline or supply an FPL " +
				"session cookie to read the pre-deadline squad.",
		})
		return
	}
	if errors.Is(err, fplimporter.ErrNeedsAuth) {
		http.Error(w, "FPL rejected the supplied session cookie.", http.StatusUnauthorized)
		return
	}
	if err != nil {
		log.Printf("❌ Entry sync failed for %d: %v", entryID, err)
		http.Error(w, "Failed to sync entry: "+err.Error(), http.StatusInternalServerError)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "team": team})
}

func GetEntryHandler(w http.ResponseWriter, r *http.Request) {
	entryID, err := entryIDParam(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	var team model.UserTeam
	if err := repository.DB.Where("entry_id = ?", entryID).First(&team).Error; err != nil {
		http.Error(w, "Entry not synced yet", http.StatusNotFound)
		return
	}

	var picks []model.UserTeamPlayer
	repository.DB.Where("user_team_id = ?", team.ID).Order("position ASC").Find(&picks)

	writeJSON(w, http.StatusOK, map[string]any{"team": team, "picks": picks})
}

// AdviceHandler returns the start/bench recommendation for the upcoming
// gameweek.
func AdviceHandler(w http.ResponseWriter, r *http.Request) {
	entryID, err := entryIDParam(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	rec, err := advice.Build(repository.DB, entryID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

func AskAIHandler(w http.ResponseWriter, r *http.Request) {
	var req askReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Message == "" {
		http.Error(w, "Invalid request", http.StatusBadRequest)
		return
	}

	prompt := req.Message
	if req.EntryID > 0 {
		if rec, err := advice.Build(repository.DB, req.EntryID); err == nil {
			if ctxJSON, err := json.Marshal(rec); err == nil {
				prompt = fmt.Sprintf(
					"You are an FPL assistant. Here is the manager's current squad analysis as JSON:\n%s\n\n"+
						"Answer their question using this data. Be concise and specific, and respect the "+
						"data_mode field: if it is %q there are no games played yet, so do not invent recent form.\n\n"+
						"Question: %s",
					string(ctxJSON), advice.ModePreseason, req.Message)
			}
		}
	}

	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()

	reply, err := ai.CallGemini(ctx, prompt)
	if err != nil {
		http.Error(w, "Gemini API failed: "+err.Error(), http.StatusInternalServerError)
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"reply": reply})
}

func entryIDParam(r *http.Request) (int, error) {
	raw := chi.URLParam(r, "id")
	id, err := strconv.Atoi(raw)
	if err != nil || id <= 0 {
		return 0, fmt.Errorf("invalid entry id %q", raw)
	}
	return id, nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("⚠️ failed to write JSON response: %v", err)
	}
}
