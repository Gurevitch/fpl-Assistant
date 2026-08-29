package advice

import (
	"fmt"
	"math"
	"sort"
	"time"

	"bitbucket.org/Local/fpl-assistant/backend/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// LogProjections records a recommendation's projections so they can be scored
// once the gameweek is played.
//
// Re-running for the same gameweek overwrites rather than duplicating, because
// the advice is expected to be regenerated several times before a deadline and
// only the last version is the one acted on.
func LogProjections(db *gorm.DB, rec *Recommendation) (int, error) {
	if rec == nil || len(rec.Squad) == 0 {
		return 0, nil
	}

	rows := make([]model.ProjectionLog, 0, len(rec.Squad))
	for _, p := range rec.Squad {
		c := p.Components
		rows = append(rows, model.ProjectionLog{
			Event:    rec.Gameweek,
			PlayerID: p.PlayerID,
			EntryID:  rec.EntryID,
			WebName:  p.WebName,
			Position: p.Position,
			Price:    p.Price,

			Projected: p.Score,
			DataMode:  rec.DataMode,

			Base:         c.Base,
			Difficulty:   c.Difficulty,
			Home:         c.Home,
			MinutesF:     c.Minutes,
			Availability: c.Availability,
			DefconPts:    c.Defcon,

			DefconChance:    p.DefconHitChance,
			DefconThreshold: defconThresholdFor(p.Position),

			Fixtures: c.Fixtures,
			FDR:      c.FDR,
			IsHome:   c.IsHome,
			Started:  p.CurrentlyStarting,

			CreatedAt: time.Now(),
		})
	}

	err := db.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "event"}, {Name: "player_id"}, {Name: "entry_id"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"web_name", "position", "price", "projected", "data_mode",
			"base", "difficulty", "home", "minutes_f", "availability", "defcon_pts",
			"defcon_chance", "defcon_threshold", "fixtures", "fdr", "is_home", "started",
		}),
	}).Create(&rows).Error
	if err != nil {
		return 0, fmt.Errorf("log projections for gw%d: %w", rec.Gameweek, err)
	}
	return len(rows), nil
}

// SettleProjections fills in what actually happened for a played gameweek.
//
// It reads from player_gameweek_stats, so the live import must have run for
// that gameweek first. Projections with no matching stat row are left unsettled
// rather than recorded as zero — a missing row means "not imported", not
// "scored nothing", and conflating the two would poison the error figures.
func SettleProjections(db *gorm.DB, event int) (int, error) {
	var logs []model.ProjectionLog
	if err := db.Where("event = ? AND settled = ?", event, false).Find(&logs).Error; err != nil {
		return 0, fmt.Errorf("load projections: %w", err)
	}
	if len(logs) == 0 {
		return 0, nil
	}

	ids := make([]uint, 0, len(logs))
	for _, l := range logs {
		ids = append(ids, l.PlayerID)
	}

	var stats []model.PlayerGameweekStat
	if err := db.Where("event = ? AND player_id IN ?", event, ids).Find(&stats).Error; err != nil {
		return 0, fmt.Errorf("load gameweek stats: %w", err)
	}
	byID := make(map[uint]model.PlayerGameweekStat, len(stats))
	for _, s := range stats {
		byID[s.PlayerID] = s
	}

	now := time.Now()
	settled := 0
	for _, l := range logs {
		s, ok := byID[l.PlayerID]
		if !ok {
			continue
		}
		pts, mins, dc := s.TotalPoints, s.Minutes, s.DefensiveContribution
		hit := dc >= l.DefconThreshold

		err := db.Model(&model.ProjectionLog{}).Where("id = ?", l.ID).Updates(map[string]any{
			"settled":        true,
			"actual":         &pts,
			"actual_minutes": &mins,
			"actual_defcon":  &dc,
			"defcon_hit":     &hit,
			"settled_at":     &now,
		}).Error
		if err != nil {
			return settled, fmt.Errorf("settle projection %d: %w", l.ID, err)
		}
		settled++
	}
	return settled, nil
}

// --- reporting ------------------------------------------------------------

// Bucket is an error summary for one slice of the data.
type Bucket struct {
	Label string  `json:"label"`
	N     int     `json:"n"`
	MAE   float64 `json:"mae"`  // mean absolute error
	Bias  float64 `json:"bias"` // mean signed error; positive = over-projecting
}

// CalibrationBand compares a modelled probability against the observed rate.
type CalibrationBand struct {
	Predicted float64 `json:"predicted"`
	Observed  float64 `json:"observed"`
	N         int     `json:"n"`
}

// AccuracyReport scores the engine against reality.
type AccuracyReport struct {
	Events    []int  `json:"events"`
	Settled   int    `json:"settled"`
	Unsettled int    `json:"unsettled"`
	Note      string `json:"note"`

	Overall Bucket `json:"overall"`

	// Baseline is the error of simply predicting the same number for everyone.
	// If the model cannot beat this, its complexity is not earning anything.
	BaselineMAE   float64 `json:"baseline_mae"`
	BeatsBaseline bool    `json:"beats_baseline"`

	ByFDR      []Bucket `json:"by_fdr"`
	ByPosition []Bucket `json:"by_position"`
	ByDataMode []Bucket `json:"by_data_mode"`
	ByVenue    []Bucket `json:"by_venue"`

	DefconCalibration []CalibrationBand `json:"defcon_calibration"`

	WorstMisses []model.ProjectionLog `json:"worst_misses"`
	Findings    []string              `json:"findings"`
}

// BuildAccuracyReport summarises settled projections. Passing event 0 covers
// every settled gameweek.
func BuildAccuracyReport(db *gorm.DB, event int) (*AccuracyReport, error) {
	q := db.Where("settled = ?", true)
	if event > 0 {
		q = q.Where("event = ?", event)
	}
	var logs []model.ProjectionLog
	if err := q.Find(&logs).Error; err != nil {
		return nil, fmt.Errorf("load settled projections: %w", err)
	}

	var unsettled int64
	uq := db.Model(&model.ProjectionLog{}).Where("settled = ?", false)
	if event > 0 {
		uq = uq.Where("event = ?", event)
	}
	uq.Count(&unsettled)

	rep := &AccuracyReport{Settled: len(logs), Unsettled: int(unsettled)}
	if len(logs) == 0 {
		rep.Note = "No settled projections yet. Log projections before a deadline, " +
			"then settle after the gameweek's data is checked."
		return rep, nil
	}

	seen := map[int]bool{}
	for _, l := range logs {
		seen[l.Event] = true
	}
	for e := range seen {
		rep.Events = append(rep.Events, e)
	}
	sort.Ints(rep.Events)

	rep.Overall = bucket("all", logs)

	// Baseline: predict the mean actual for everyone. Beating this is the
	// minimum bar for the model earning its complexity.
	var sum float64
	for _, l := range logs {
		sum += float64(*l.Actual)
	}
	mean := sum / float64(len(logs))
	var bsum float64
	for _, l := range logs {
		bsum += math.Abs(mean - float64(*l.Actual))
	}
	rep.BaselineMAE = round2(bsum / float64(len(logs)))
	rep.BeatsBaseline = rep.Overall.MAE < rep.BaselineMAE

	rep.ByFDR = groupBy(logs, func(l model.ProjectionLog) string {
		if l.Fixtures == 0 {
			return "blank"
		}
		return fmt.Sprintf("FDR %d", l.FDR)
	})
	rep.ByPosition = groupBy(logs, func(l model.ProjectionLog) string { return l.Position })
	rep.ByDataMode = groupBy(logs, func(l model.ProjectionLog) string { return l.DataMode })
	rep.ByVenue = groupBy(logs, func(l model.ProjectionLog) string {
		if l.Fixtures == 0 {
			return "blank"
		}
		if l.IsHome {
			return "home"
		}
		return "away"
	})
	rep.DefconCalibration = calibrateDefcon(logs)
	rep.WorstMisses = worstMisses(logs, 8)
	rep.Findings = findings(rep)

	return rep, nil
}

func bucket(label string, logs []model.ProjectionLog) Bucket {
	if len(logs) == 0 {
		return Bucket{Label: label}
	}
	var abs, signed float64
	for _, l := range logs {
		e := l.Error()
		abs += math.Abs(e)
		signed += e
	}
	n := float64(len(logs))
	return Bucket{Label: label, N: len(logs), MAE: round2(abs / n), Bias: round2(signed / n)}
}

func groupBy(logs []model.ProjectionLog, key func(model.ProjectionLog) string) []Bucket {
	groups := map[string][]model.ProjectionLog{}
	for _, l := range logs {
		k := key(l)
		groups[k] = append(groups[k], l)
	}
	out := make([]Bucket, 0, len(groups))
	for k, g := range groups {
		out = append(out, bucket(k, g))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Label < out[j].Label })
	return out
}

// calibrateDefcon compares the modelled hit probability with the observed rate.
// A well-calibrated band has Observed close to Predicted.
func calibrateDefcon(logs []model.ProjectionLog) []CalibrationBand {
	type acc struct {
		n, hits int
	}
	bands := map[float64]*acc{}
	for _, l := range logs {
		if l.DefconHit == nil || l.DefconChance <= 0 {
			continue
		}
		// Only judge players who actually featured; a DEFCON miss caused by not
		// playing is a minutes error, not a calibration error.
		if l.ActualMinutes == nil || *l.ActualMinutes == 0 {
			continue
		}
		b := bands[l.DefconChance]
		if b == nil {
			b = &acc{}
			bands[l.DefconChance] = b
		}
		b.n++
		if *l.DefconHit {
			b.hits++
		}
	}
	out := make([]CalibrationBand, 0, len(bands))
	for p, a := range bands {
		out = append(out, CalibrationBand{
			Predicted: p,
			Observed:  round2(float64(a.hits) / float64(a.n)),
			N:         a.n,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Predicted < out[j].Predicted })
	return out
}

func worstMisses(logs []model.ProjectionLog, n int) []model.ProjectionLog {
	s := append([]model.ProjectionLog(nil), logs...)
	sort.Slice(s, func(i, j int) bool { return math.Abs(s[i].Error()) > math.Abs(s[j].Error()) })
	if len(s) > n {
		s = s[:n]
	}
	return s
}

// findings turns the numbers into plain statements, including the negative
// ones. A report that only ever flatters the model is useless.
func findings(rep *AccuracyReport) []string {
	var out []string

	if rep.Settled < 30 {
		out = append(out, fmt.Sprintf(
			"⚠️ Only %d settled projections — far too few to conclude anything. Treat everything below as provisional.",
			rep.Settled))
	}

	if rep.BeatsBaseline {
		out = append(out, fmt.Sprintf(
			"Model MAE %.2f beats the naive baseline of %.2f (predicting the average for everyone).",
			rep.Overall.MAE, rep.BaselineMAE))
	} else {
		out = append(out, fmt.Sprintf(
			"❗ Model MAE %.2f is no better than predicting the average for everyone (%.2f). "+
				"The extra machinery is not earning its keep yet.",
			rep.Overall.MAE, rep.BaselineMAE))
	}

	switch {
	case rep.Overall.Bias > 0.5:
		out = append(out, fmt.Sprintf("Systematically optimistic by %.2f pts per player.", rep.Overall.Bias))
	case rep.Overall.Bias < -0.5:
		out = append(out, fmt.Sprintf("Systematically pessimistic by %.2f pts per player.", -rep.Overall.Bias))
	}

	for _, b := range rep.ByFDR {
		if b.N >= 10 && math.Abs(b.Bias) > 1.0 {
			dir := "over"
			if b.Bias < 0 {
				dir = "under"
			}
			out = append(out, fmt.Sprintf(
				"%s: %s-projecting by %.2f across %d players — difficultyFactor may need adjusting.",
				b.Label, dir, math.Abs(b.Bias), b.N))
		}
	}

	for _, c := range rep.DefconCalibration {
		if c.N >= 10 && math.Abs(c.Observed-c.Predicted) > 0.20 {
			out = append(out, fmt.Sprintf(
				"DEFCON band %.0f%%: players actually hit it %.0f%% of the time (n=%d) — band is miscalibrated.",
				c.Predicted*100, c.Observed*100, c.N))
		}
	}

	return out
}

func defconThresholdFor(pos string) int {
	if pos == "DEF" || pos == "GK" {
		return 10
	}
	return 12
}
