package subscription

import (
	"testing"
	"time"
)

func TestWindowElapsed(t *testing.T) {
	start := time.Date(2026, 12, 14, 18, 20, 0, 0, time.UTC)
	w := Window{StartsAt: start, ResetsAt: start.Add(5 * time.Hour)}
	if got, ok := w.Elapsed(start.Add(68 * time.Minute)); !ok || got < 0.226 || got > 0.227 {
		t.Fatal(got, ok)
	}
	if got, ok := w.Elapsed(start); !ok || got != 0 {
		t.Fatal("window start", got, ok)
	}
	for name, tc := range map[string]struct {
		w   Window
		now time.Time
	}{
		"no start":       {Window{ResetsAt: w.ResetsAt}, start},
		"no reset":       {Window{StartsAt: start}, start},
		"reset passed":   {w, w.ResetsAt},
		"before start":   {w, start.Add(-time.Minute)},
		"reversed range": {Window{StartsAt: w.ResetsAt, ResetsAt: start}, start.Add(time.Hour)},
	} {
		if _, ok := tc.w.Elapsed(tc.now); ok {
			t.Error(name)
		}
	}
	if !StartBefore(time.Time{}, time.Hour).IsZero() || !StartBefore(start, 0).IsZero() || !StartBefore(start, time.Hour).Equal(start.Add(-time.Hour)) {
		t.Fatal("StartBefore")
	}
}
