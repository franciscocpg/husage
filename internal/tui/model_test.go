package tui

import (
	"context"
	"errors"
	"image/color"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/franciscocpg/husage/internal/subscription"
)

func TestCardSpacingKeepsDashboardBackground(t *testing.T) {
	accounts, _ := (subscription.Demo{}).Load(context.Background())
	for _, width := range []int{80, 120, 200} {
		rows := base.Width(width).Render(dashboard.renderAccountRows(accounts, width, time.UTC, time.Now()))
		buffer := uv.NewScreenBuffer(width, lipgloss.Height(rows))
		uv.NewStyledString(rows).Draw(buffer, buffer.Bounds())
		for y := 0; y < buffer.Height(); y++ {
			for x := 0; x < buffer.Width(); x++ {
				cell := buffer.CellAt(x, y)
				if cell.Content != " " {
					continue
				}
				if cell.Style.Bg == nil || color.RGBAModel.Convert(cell.Style.Bg) != color.RGBAModel.Convert(bg) {
					t.Errorf("width %d: space at (%d,%d) exposes the terminal background", width, x, y)
					break
				}
			}
		}
	}
}

func TestSnapshotKeepsTerminalBackground(t *testing.T) {
	accounts, _ := (subscription.Demo{}).Load(context.Background())
	for _, dark := range []bool{true, false} {
		snapshot := Snapshot(accounts, 120, time.UTC, time.Now(), dark)
		buffer := uv.NewScreenBuffer(120, lipgloss.Height(snapshot))
		uv.NewStyledString(snapshot).Draw(buffer, buffer.Bounds())
		inkUsed := false
		for y := 0; y < buffer.Height(); y++ {
			for x := 0; x < buffer.Width(); x++ {
				cell := buffer.CellAt(x, y)
				if cell.Style.Bg != nil {
					t.Fatalf("dark=%v: cell (%d,%d) paints a background", dark, x, y)
				}
				if cell.Style.Fg != nil && color.RGBAModel.Convert(cell.Style.Fg) == color.RGBAModel.Convert(ink) {
					inkUsed = true
				}
			}
		}
		if inkUsed != dark {
			t.Fatalf("dark=%v: light text used=%v", dark, inkUsed)
		}
	}
}

func TestFailedRefreshLabelsRecentCachedUsageAsStale(t *testing.T) {
	accounts, _ := (subscription.Demo{}).Load(context.Background())
	a := accounts[0]
	a.Error = "No Claude login found. Sign in again: " + strings.Repeat("CLAUDE_CONFIG_DIR=/saved/profile claude auth login ", 20)
	a.Stale = true
	view := ansi.Strip(dashboard.renderAccount(a, 100, time.UTC, a.UpdatedAt.Add(time.Minute)))
	for _, text := range []string{"38% used", a.Source + " · stale data · updated 1m ago"} {
		if !strings.Contains(view, text) {
			t.Fatalf("cached usage display missing %q", text)
		}
	}
	if strings.Contains(view, "Sign in again") || strings.Contains(view, "CLAUDE_CONFIG_DIR") || strings.Contains(view, "last successful read") || strings.Count(view, "stale data") != 1 {
		t.Fatal("cached card displayed verbose or duplicate error information", view)
	}
	a.Error = ""
	if lipgloss.Height(view) != lipgloss.Height(dashboard.renderAccount(a, 100, time.UTC, a.UpdatedAt.Add(time.Minute))) {
		t.Fatal("cached refresh error changed card height")
	}
	a.Stale, a.Error = false, ""
	if strings.Contains(ansi.Strip(dashboard.renderAccount(a, 100, time.UTC, a.UpdatedAt)), "stale data") {
		t.Fatal("successful refresh retained stale warning")
	}
}

func TestStaleMetadataUsesDashboardTimezone(t *testing.T) {
	loc := time.FixedZone("America/Sao_Paulo", -3*60*60)
	a := subscription.Account{Source: "Claude API", UpdatedAt: time.Date(2026, 9, 20, 6, 39, 0, 0, time.UTC)}
	for _, failed := range []bool{false, true} {
		a.Stale = failed
		view := ansi.Strip(dashboard.renderAccount(a, 100, loc, a.UpdatedAt.Add(2*time.Hour)))
		if !strings.Contains(view, "Claude API · stale data · updated Sep 20, 3:39am") || strings.Count(view, "stale") != 1 {
			t.Fatal(view)
		}
	}
}

func TestStaleMetadataExplainsTransientFailure(t *testing.T) {
	loc := time.FixedZone("America/Sao_Paulo", -3*60*60)
	updated := time.Date(2026, 9, 29, 14, 14, 0, 0, time.UTC)
	a := subscription.Account{Source: "Claude API", UpdatedAt: updated, Stale: true, StaleReason: "API temporarily unavailable", RetryAt: updated.Add(17 * time.Minute)}
	now := updated.Add(12 * time.Minute)
	view := ansi.Strip(dashboard.renderAccount(a, 120, loc, now))
	if !strings.Contains(view, "Claude API · stale data · API temporarily unavailable, retrying 11:31am · updated 12m ago") {
		t.Fatal(view)
	}
	a.RetryAt = a.RetryAt.Add(24 * time.Hour)
	if view := ansi.Strip(dashboard.renderAccount(a, 120, loc, now)); !strings.Contains(view, "retrying Sep 30 at 11:31am") {
		t.Fatal(view)
	}
	a.StaleReason = ""
	if view := ansi.Strip(dashboard.renderAccount(a, 120, loc, now)); !strings.Contains(view, "Claude API · stale data · updated 12m ago") || strings.Contains(view, "retrying") {
		t.Fatal(view)
	}
}

func TestRetryTimeShowsTheReloadThatRetries(t *testing.T) {
	loc := time.FixedZone("America/Sao_Paulo", -3*60*60)
	tick := time.Date(2026, 9, 29, 14, 26, 0, 0, time.UTC)
	a := subscription.Account{Source: "Claude API", UpdatedAt: tick.Add(-12 * time.Minute), Stale: true, StaleReason: "API temporarily unavailable", RetryAt: tick.Add(subscription.FetchCooldown)}
	for _, tc := range []struct {
		every time.Duration
		want  string
	}{
		{5 * time.Minute, "retrying 11:31am"},
		{15 * time.Minute, "retrying 11:41am"},
		{2 * time.Minute, "retrying 11:32am"},
	} {
		m := New(context.Background(), nil, tc.every, loc, false)
		m.width, m.loaded, m.accounts, m.now = 200, true, []subscription.Account{a}, tick
		m.nextReload = tick.Add(tc.every)
		if view := ansi.Strip(strings.Join(m.bodyLines(), "\n")); !strings.Contains(view, tc.want) {
			t.Errorf("reload every %s: %s", tc.every, view)
		}
	}
}

func TestSnapshotOmitsRetryTime(t *testing.T) {
	updated := time.Date(2026, 9, 29, 14, 14, 0, 0, time.UTC)
	a := subscription.Account{Provider: "Claude Code", Source: "Claude API", UpdatedAt: updated, Stale: true, StaleReason: "API temporarily unavailable", RetryAt: updated.Add(17 * time.Minute)}
	view := ansi.Strip(Snapshot([]subscription.Account{a}, 200, time.UTC, updated.Add(12*time.Minute), true))
	if !strings.Contains(view, "Claude API · stale data · API temporarily unavailable · updated 12m ago") || strings.Contains(view, "retrying") {
		t.Fatal(view)
	}
}

func TestAuthenticationWarningReplacesVerboseError(t *testing.T) {
	accounts, _ := (subscription.Demo{}).Load(context.Background())
	for _, cached := range []bool{true, false} {
		a := accounts[0]
		a.Warning = "Login required. Sign in again for this profile, then press r."
		a.Error = "Missing credentials. Sign in again: " + strings.Repeat("CLAUDE_CONFIG_DIR=/private/profile claude auth login ", 20)
		a.Stale = cached
		if !cached {
			a.Windows = nil
			a.UpdatedAt = time.Time{}
		}
		for _, width := range []int{40, 80, 120} {
			view := ansi.Strip(dashboard.renderAccount(a, width, time.UTC, time.Now()))
			if !strings.Contains(view, "Login required.") || strings.Contains(view, "CLAUDE_CONFIG_DIR") || strings.Contains(view, "Missing credentials") {
				t.Fatalf("compact warning missing or verbose error leaked: %s", view)
			}
			if lipgloss.Width(view) > width {
				t.Fatalf("warning exceeds card width %d", width)
			}
			if cached && (!strings.Contains(view, "38% used") || strings.Count(view, "stale data") != 1) {
				t.Fatalf("cached usage or stale status lost: %s", view)
			}
		}
	}
}

func TestAccountWithoutCachedUsageStillShowsError(t *testing.T) {
	a := subscription.Account{Source: "Claude API", Error: "Sign in with Claude to load usage."}
	view := ansi.Strip(dashboard.renderAccount(a, 100, time.UTC, time.Now()))
	if !strings.Contains(view, a.Error) || !strings.Contains(view, "waiting for usage") || strings.Contains(view, "stale data") {
		t.Fatal(view)
	}
}

func TestLayoutFitsTerminalAndKeepsBarsOnOneLine(t *testing.T) {
	a, _ := (subscription.Demo{}).Load(context.Background())
	for _, w := range []int{40, 60, 80, 120} {
		m := New(context.Background(), subscription.Demo{}, time.Minute, time.UTC, true)
		m.accounts = a
		m.loaded = true
		m.loading = false
		m.width = w
		m.height = 24
		view := m.View().Content
		if lines := strings.Split(ansi.Strip(view), "\n"); len(lines) != 24 {
			t.Fatalf("height %d", len(lines))
		}
		for _, line := range strings.Split(view, "\n") {
			if ansi.StringWidth(line) > w {
				t.Fatalf("width %d overflow %d", w, ansi.StringWidth(line))
			}
		}
		card := ansi.Strip(dashboard.renderAccount(a[0], w, time.UTC, time.Now()))
		for _, line := range strings.Split(card, "\n") {
			if strings.Contains(line, "%") && !strings.Contains(line, "% used") {
				t.Fatalf("split usage label at width %d: %q", w, line)
			}
			if strings.Contains(line, "●") && !strings.Contains(line, "● active") {
				t.Fatalf("split active badge at width %d", w)
			}
		}
	}
}

func TestScrollingRefreshAndFailure(t *testing.T) {
	a, _ := (subscription.Demo{}).Load(context.Background())
	m := New(context.Background(), subscription.Demo{}, time.Minute, time.UTC, false)
	m.accounts = a
	m.loaded = true
	m.loading = false
	next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnd})
	m = next.(Model)
	if m.offset == 0 || !strings.Contains(ansi.Strip(m.View().Content), "Personal") {
		t.Fatal("cannot scroll to second subscription")
	}
	next, cmd := m.Update(tea.KeyPressMsg{Code: 'r'})
	m = next.(Model)
	if cmd == nil || !m.loading {
		t.Fatal("refresh does not load")
	}
	_, cmd = m.Update(tea.KeyPressMsg{Code: 'r'})
	if cmd != nil {
		t.Fatal("duplicate in-flight refresh")
	}
	next, _ = m.Update(resultMsg{err: errors.New("temporary failure")})
	m = next.(Model)
	if len(m.accounts) != 2 || m.err == nil || m.loading {
		t.Fatal("failed refresh discarded successful data")
	}
	_, cmd = m.Update(tea.KeyPressMsg{Code: 'q'})
	if cmd == nil {
		t.Fatal("quit does not exit")
	}
}

func TestSubscriptionsReflowOnResize(t *testing.T) {
	accounts, _ := (subscription.Demo{}).Load(context.Background())
	accounts[1].Provider = accounts[0].Provider
	m := New(context.Background(), subscription.Demo{}, time.Minute, time.UTC, true)
	m.accounts, m.loaded, m.loading = accounts, true, false
	for _, width := range []int{120, 80, 86, 160, 40} {
		next, _ := m.Update(tea.WindowSizeMsg{Width: width, Height: 40})
		m = next.(Model)
		lines := m.bodyLines()
		workRow, personalRow := -1, -1
		bottoms := 0
		for i, line := range lines {
			plain := ansi.Strip(line)
			if strings.Contains(plain, "Acme Team") {
				workRow = i
			}
			if strings.Contains(plain, "Personal · Pro") {
				personalRow = i
			}
			if strings.Count(plain, "╰") == 2 {
				bottoms++
			}
			if ansi.StringWidth(line) > width-4 {
				t.Fatalf("cards overflow width %d", width)
			}
		}
		if workRow < 0 || personalRow < 0 {
			t.Fatalf("subscription missing at width %d", width)
		}
		if width >= 86 && (workRow != personalRow || bottoms != 1) {
			t.Fatalf("cards not side by side with aligned bottoms at width %d", width)
		}
		if width < 86 && workRow >= personalRow {
			t.Fatalf("narrow terminal did not stack cards at width %d", width)
		}
	}
}

func TestExtraSubscriptionsWrapAndRemainScrollable(t *testing.T) {
	accounts, _ := (subscription.Demo{}).Load(context.Background())
	accounts[1].Provider = accounts[0].Provider
	third := accounts[1]
	third.ID, third.Name = "third", "Third subscription"
	third.Error = strings.Repeat("A recoverable usage error. ", 6)
	accounts = append(accounts, third)
	m := New(context.Background(), subscription.Demo{}, time.Minute, time.UTC, true)
	m.accounts, m.loaded, m.loading = accounts, true, false
	m.width = 120
	firstLine, thirdLine := -1, -1
	for i, line := range m.bodyLines() {
		if strings.Contains(line, "Acme Team") {
			firstLine = i
		}
		if strings.Contains(line, "Third subscription") {
			thirdLine = i
		}
		if ansi.StringWidth(line) > m.contentWidth() {
			t.Fatal("wrapped row overflow")
		}
	}
	if firstLine < 0 || thirdLine <= firstLine {
		t.Fatal("extra card did not wrap")
	}
	next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnd})
	m = next.(Model)
	if m.offset == 0 || !strings.Contains(ansi.Strip(m.View().Content), "recoverable usage error") {
		t.Fatal("wrapped subscription inaccessible")
	}
	m.offset = thirdLine
	if !strings.Contains(ansi.Strip(m.View().Content), "Third subscription") {
		t.Fatal("wrapped subscription heading inaccessible")
	}
	snapshot := Snapshot(accounts, 200, time.UTC, time.Now(), true)
	for _, line := range strings.Split(snapshot, "\n") {
		if strings.Contains(line, "Acme Team") && strings.Contains(line, "Personal · Pro") && strings.Contains(line, "Third subscription") {
			return
		}
	}
	t.Fatal("wide snapshot did not put all subscriptions in one row")
}

func TestResetAndUntrustedText(t *testing.T) {
	loc, _ := time.LoadLocation("America/Sao_Paulo")
	now := time.Date(2026, 9, 19, 1, 0, 0, 0, time.UTC)
	reset := time.Date(2026, 9, 19, 3, 20, 0, 0, time.UTC)
	if got := resetText(reset, loc, now); got != "Resets Sep 19 at 12:20am (America/Sao_Paulo)" {
		t.Fatal(got)
	}
	if !strings.Contains(resetText(reset, loc, reset.Add(time.Minute)), "Reset passed") {
		t.Fatal("past reset shown as future")
	}
	if resetText(time.Time{}, loc, now) != "Reset time unavailable" {
		t.Fatal("missing reset fabricated")
	}
	if got := safe("name\x1b[2J\n\a"); got != "name" {
		t.Fatalf("unsafe text: %q", got)
	}
}

func TestProviderSectionsKeepMixedAccountsTogether(t *testing.T) {
	demo, _ := (subscription.Demo{}).Load(context.Background())
	claudeSecond, codexSecond := demo[0], demo[1]
	claudeSecond.Name, claudeSecond.Active = "Second Claude", false
	codexSecond.Name = "Second Codex"
	accounts := []subscription.Account{demo[0], demo[1], claudeSecond, codexSecond}
	for _, width := range []int{40, 80, 120, 200} {
		m := New(context.Background(), subscription.Demo{}, time.Minute, time.UTC, false)
		m.accounts, m.loaded, m.loading = accounts, true, false
		m.width = width
		body := ansi.Strip(strings.Join(m.bodyLines(), "\n"))
		claudeHeader := strings.Index(body, "Claude Code · 2 subscriptions")
		codexHeader := strings.Index(body, "Codex · 2 subscriptions")
		if claudeHeader < 0 || codexHeader <= claudeHeader {
			t.Fatalf("missing or misplaced provider headings at width %d", width)
		}
		for _, name := range []string{"Acme Team", "Second Claude"} {
			if position := strings.Index(body, name); position <= claudeHeader || position >= codexHeader {
				t.Fatalf("%s outside Claude section at width %d", name, width)
			}
		}
		for _, name := range []string{"Personal · Pro", "Second Codex"} {
			if strings.Index(body, name) <= codexHeader {
				t.Fatalf("%s outside Codex section at width %d", name, width)
			}
		}
		for _, line := range m.bodyLines() {
			if ansi.StringWidth(line) > m.contentWidth() {
				t.Fatalf("section overflow at width %d", width)
			}
			if width >= 86 && strings.Contains(line, "Acme Team") && !strings.Contains(line, "Second Claude") {
				t.Fatalf("same-provider cards not side by side at width %d", width)
			}
		}
		if got := ansi.Strip(dashboard.renderAccounts(accounts, m.contentWidth(), time.UTC, m.now)); got != body {
			t.Fatal("interactive and snapshot layouts differ")
		}
		next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnd})
		if next.(Model).offset == 0 {
			t.Fatal("provider sections did not scroll")
		}
	}
	if accounts[1].Provider != "Codex" {
		t.Fatal("rendering reordered source accounts")
	}
	single := ansi.Strip(dashboard.renderAccounts(accounts[:1], 80, time.UTC, time.Now()))
	if !strings.Contains(single, "Claude Code · 1 subscription") || strings.Contains(single, "Codex") {
		t.Fatal("single-provider view includes an empty group or incorrect count")
	}
}

func TestPaceMarkerShowsElapsedShareOfWindow(t *testing.T) {
	loc := time.FixedZone("America/Sao_Paulo", -3*60*60)
	start := time.Date(2026, 12, 14, 18, 20, 0, 0, time.UTC)
	session := subscription.Window{Label: "Current session", Used: 16, StartsAt: start, ResetsAt: start.Add(5 * time.Hour)}
	week := subscription.Window{Label: "Current week", Used: 6, StartsAt: start.Add(-26 * time.Hour), ResetsAt: start.Add(-26*time.Hour + 7*24*time.Hour)}
	now := start.Add(68 * time.Minute)

	// 40 columns of bar plus " 16% used": the marker sits in cell 9 (22.7%).
	bar := ansi.Strip(dashboard.renderBar(session.Used, 50, 0.227, true))
	if got := []rune(bar); len(got) != 50 || string(got[9]) != paceMarker || strings.Count(bar, paceMarker) != 1 || !strings.HasSuffix(bar, " 16% used") {
		t.Fatalf("%q", bar)
	}
	// Usage ahead of pace keeps the marker inside the filled cells.
	if got := []rune(ansi.Strip(dashboard.renderBar(80, 50, 0.5, true))); string(got[20]) != paceMarker || string(got[19]) != "█" || string(got[21]) != "█" {
		t.Fatalf("%q", string(got))
	}
	for _, elapsed := range []float64{0, 1, 1.5} {
		if bar := ansi.Strip(dashboard.renderBar(10, 50, elapsed, true)); strings.Count(bar, paceMarker) != 1 || len([]rune(bar)) != 50 {
			t.Fatalf("elapsed %v: %q", elapsed, bar)
		}
	}
	if strings.Contains(ansi.Strip(dashboard.renderBar(10, 50, 0.5, false)), paceMarker) {
		t.Fatal("marker without a known window")
	}

	if got := paceText(session, now); got != "1h 8m of 5h" {
		t.Fatal(got)
	}
	if got := paceText(week, now); got != "day 2 of 7" {
		t.Fatal(got)
	}
	month := subscription.Window{StartsAt: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), ResetsAt: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)}
	if got := paceText(month, time.Date(2026, 12, 14, 23, 0, 0, 0, time.UTC)); got != "day 14 of 31" {
		t.Fatal(got)
	}
	if got := paceText(session, start.Add(30*time.Second)); got != "0m of 5h" {
		t.Fatal(got)
	}

	a := subscription.Account{Name: "Max", Source: "Claude API", UpdatedAt: now, Windows: []subscription.Window{session, week, {Label: "Included usage", Used: 5, ResetsAt: week.ResetsAt}}}
	view := ansi.Strip(dashboard.renderAccount(a, 100, loc, now))
	for _, text := range []string{"Resets 8:20pm (America/Sao_Paulo) · " + paceMarker + " 1h 8m of 5h", "Resets Dec 20 at 1:20pm (America/Sao_Paulo) · " + paceMarker + " day 2 of 7"} {
		if !strings.Contains(view, text) {
			t.Fatalf("missing %q:\n%s", text, view)
		}
	}
	if strings.Count(view, paceMarker) != 4 {
		t.Fatalf("a window without a start shows a pace:\n%s", view)
	}
	// Narrow cards keep one reset line and drop only the explanation.
	narrow := dashboard.renderAccount(a, 40, loc, now)
	a.Windows[0].StartsAt, a.Windows[1].StartsAt = time.Time{}, time.Time{}
	if lipgloss.Height(narrow) != lipgloss.Height(dashboard.renderAccount(a, 40, loc, now)) || strings.Contains(ansi.Strip(narrow), "day 2 of 7") || strings.Count(ansi.Strip(narrow), paceMarker) < 2 {
		t.Fatalf("narrow card:\n%s", ansi.Strip(narrow))
	}
	// After the reset passes, stale usage shows no pace.
	if strings.Contains(ansi.Strip(dashboard.renderAccount(subscription.Account{Windows: []subscription.Window{session}}, 100, loc, session.ResetsAt.Add(time.Minute))), paceMarker) {
		t.Fatal("pace shown after reset")
	}
}
