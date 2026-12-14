package cursor

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/franciscocpg/husage/internal/subscription"
)

const dashboardURL = "https://api2.cursor.sh/aiserver.v1.DashboardService/"

var errRejected = errors.New("Grok Build rejected this login. Open the Grok Build (Cursor) CLI to renew it, or run cursor-agent login, then press r.")

type transientError struct {
	detail string
	reason string
}

func (e transientError) Error() string { return e.detail }

type identity struct {
	AuthID   string `json:"authId"`
	UserID   int64  `json:"userId"`
	Email    string `json:"email"`
	TeamID   int64  `json:"teamId"`
	TeamName string `json:"teamName"`
}

func (i identity) key() string { return fmt.Sprintf("cursor:%s:%d:%d", i.AuthID, i.UserID, i.TeamID) }
func (i identity) valid() bool { return i.AuthID != "" || i.UserID > 0 }

type usage struct {
	BillingCycleStart json.RawMessage `json:"billingCycleStart"` // Only places the pace marker; never fails a read.
	BillingCycleEnd   json.Number     `json:"billingCycleEnd"`   // protobuf int64: epoch milliseconds
	Plan              *struct {
		TotalPercent *float64 `json:"totalPercentUsed"`
		AutoPercent  *float64 `json:"autoPercentUsed"`
		APIPercent   *float64 `json:"apiPercentUsed"`
		Included     float64  `json:"includedSpend"` // protobuf scalar: omitted means zero
		Limit        *float64 `json:"limit"`
	} `json:"planUsage"`
	Spend *struct {
		Used  float64  `json:"individualUsed"` // protobuf scalar: omitted means zero
		Limit *float64 `json:"individualLimit"`
	} `json:"spendLimitUsage"`
}

func (u usage) windows() ([]subscription.Window, error) {
	var reset time.Time
	if u.BillingCycleEnd != "" {
		ms, err := u.BillingCycleEnd.Int64()
		if err != nil || ms < 0 {
			return nil, errors.New("Grok Build returned an invalid billing cycle.")
		}
		if ms > 0 {
			reset = time.UnixMilli(ms)
		}
	}
	start := cycleStart(u.BillingCycleStart, reset)
	var windows []subscription.Window
	add := func(label string, percent *float64) error {
		if percent == nil {
			return nil
		}
		if math.IsNaN(*percent) || math.IsInf(*percent, 0) || *percent < 0 {
			return errors.New("Grok Build returned an invalid usage percentage.")
		}
		windows = append(windows, subscription.Window{Label: label, Used: *percent, StartsAt: start, ResetsAt: reset})
		return nil
	}
	if u.Plan != nil {
		total := u.Plan.TotalPercent
		if total == nil && u.Plan.Limit != nil && *u.Plan.Limit > 0 {
			percentage := u.Plan.Included / *u.Plan.Limit * 100
			total = &percentage
		}
		for _, w := range []struct {
			label   string
			percent *float64
		}{{"Included usage", total}, {"Auto usage", u.Plan.AutoPercent}, {"API-model usage", u.Plan.APIPercent}} {
			if err := add(w.label, w.percent); err != nil {
				return nil, err
			}
		}
	}
	if u.Spend != nil && u.Spend.Limit != nil && *u.Spend.Limit > 0 {
		percent := u.Spend.Used / *u.Spend.Limit * 100
		if err := add("On-demand spend limit", &percent); err != nil {
			return nil, err
		}
	}
	if len(windows) == 0 {
		return nil, errors.New("Grok Build did not report percentage-based usage limits for this plan. Check cursor.com/dashboard for spend details.")
	}
	return windows, nil
}

// cycleStart reads the billing cycle start, expected like the end as epoch
// milliseconds; RFC 3339 is accepted too. The cycle length varies by plan, so
// without a valid start before the end no pace is shown rather than a guess.
func cycleStart(raw json.RawMessage, end time.Time) time.Time {
	if end.IsZero() || len(raw) == 0 {
		return time.Time{}
	}
	var text string
	if json.Unmarshal(raw, &text) != nil {
		text = string(raw)
	}
	var start time.Time
	if ms, err := strconv.ParseInt(text, 10, 64); err == nil && ms > 0 {
		start = time.UnixMilli(ms)
	} else if t, err := time.Parse(time.RFC3339, text); err == nil {
		start = t
	}
	if start.IsZero() || !start.Before(end) || end.Sub(start) > 400*24*time.Hour {
		return time.Time{}
	}
	return start
}

// These are read-only Connect RPCs used by the Cursor-era CLI's usage display. No agent
// session or inference request is created, and no billing setting is changed.
func (p *Provider) call(ctx context.Context, method, token string, result any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.url+method, bytes.NewBufferString("{}"))
	if err != nil {
		return errors.New("Cannot prepare Grok Build usage request.")
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Connect-Protocol-Version", "1")
	req.Header.Set("User-Agent", "husage/0.1.0")
	resp, err := p.client.Do(req)
	if err != nil {
		return transientError{"Cannot reach Grok Build usage. Retrying in 5 minutes.", "API unreachable"}
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized, http.StatusForbidden:
		return errRejected
	case http.StatusTooManyRequests:
		var delay time.Duration
		if seconds, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && seconds > 0 && seconds <= 86400 {
			delay = time.Duration(seconds) * time.Second
		} else if when, err := http.ParseTime(resp.Header.Get("Retry-After")); err == nil {
			delay = when.Sub(p.now())
		}
		if retry := p.now().Add(delay); retry.After(p.next) {
			p.next = retry
		}
		return transientError{fmt.Sprintf("Grok Build rate limit; retry after %s.", p.next.Local().Format("3:04pm")), "rate limited"}
	default:
		detail := fmt.Sprintf("Grok Build usage unavailable (HTTP %d). Retrying in 5 minutes.", resp.StatusCode)
		if resp.StatusCode >= 500 {
			return transientError{detail, "API temporarily unavailable"}
		}
		return errors.New(detail)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(result); err != nil {
		return errors.New("Grok Build returned an invalid usage response.")
	}
	return nil
}
