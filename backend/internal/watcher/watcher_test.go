package watcher

import (
	"strings"
	"testing"

	"bitbucket.org/Local/fpl-assistant/backend/internal/model"
	"bitbucket.org/Local/fpl-assistant/backend/internal/notify"
)

func target(starts int) model.Player {
	return model.Player{
		WebName: "Kudus", TeamID: 6, Status: "a",
		CurrentPrice: 6.5, SelectedByPercent: 0.1, Starts: starts,
	}
}

func titles(alerts []notify.Alert) string {
	var b strings.Builder
	for _, a := range alerts {
		b.WriteString(a.Title)
		b.WriteString("\n")
	}
	return b.String()
}

func TestDiffAlerts_FirstStartFires(t *testing.T) {
	p := target(1)
	got := diffAlerts(signature(target(0)), signature(p), p)
	if !strings.Contains(titles(got), "first start") {
		t.Errorf("a bench player's first start must alert — the only trigger these\n"+
			"cheap targets ever produce. Got: %q", titles(got))
	}
}

func TestDiffAlerts_LaterStartsAreQuiet(t *testing.T) {
	p := target(4)
	if got := diffAlerts(signature(target(3)), signature(p), p); len(got) != 0 {
		t.Errorf("only the first start is news, got %d alert(s): %s", len(got), titles(got))
	}
}

// "10" sorts below "9" as a string, so an integer comparison is required.
func TestDiffAlerts_StartCountIsComparedNumerically(t *testing.T) {
	p := target(10)
	if got := diffAlerts(signature(target(9)), signature(p), p); len(got) != 0 {
		t.Errorf("9 -> 10 is not a first start, got: %s", titles(got))
	}
}

func TestSignature_NewsKeepsPipesOut(t *testing.T) {
	p := target(2)
	p.News = "Knock - 75% chance | expected back Sat"
	s, ok := parseSig(signature(p))
	if !ok {
		t.Fatal("signature with a pipe in the news failed to parse")
	}
	if s.news != p.News {
		t.Errorf("news truncated at the pipe: %q", s.news)
	}
	if s.starts != "2" {
		t.Errorf("fields shifted, starts = %q", s.starts)
	}
}

func TestDiffAlerts_RejectsOldLayout(t *testing.T) {
	p := target(1)
	// Five fields: what the previous release wrote, before Starts was added.
	if got := diffAlerts("a|-|6|6.5|", signature(p), p); len(got) != 0 {
		t.Errorf("a stale signature layout must alert on nothing rather than guess, got: %s", titles(got))
	}
}
