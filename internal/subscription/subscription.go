// Package subscription defines the provider-neutral data displayed by husage.
package subscription

import (
	"context"
	"time"
)

const (
	cooldownSlack = 10 * time.Second
	FetchCooldown = 5*time.Minute - cooldownSlack
)

type Window struct {
	Label    string    `json:"label"`
	Used     float64   `json:"used_percent"`
	StartsAt time.Time `json:"starts_at,omitzero"` // Start of the period that ends at ResetsAt, when known.
	ResetsAt time.Time `json:"resets_at,omitzero"`
}

// Elapsed reports the fraction of the window that has passed at now, from 0 to
// 1. It is false when the start or reset is unknown, or now is outside the
// window, so a stale or unbounded window never shows a pace.
func (w Window) Elapsed(now time.Time) (float64, bool) {
	if w.StartsAt.IsZero() || w.ResetsAt.IsZero() || !w.StartsAt.Before(w.ResetsAt) || now.Before(w.StartsAt) || !now.Before(w.ResetsAt) {
		return 0, false
	}
	return float64(now.Sub(w.StartsAt)) / float64(w.ResetsAt.Sub(w.StartsAt)), true
}

// StartBefore returns the start of a fixed-length window that resets at reset,
// or the zero time when the reset is unknown.
func StartBefore(reset time.Time, length time.Duration) time.Time {
	if reset.IsZero() || length <= 0 {
		return time.Time{}
	}
	return reset.Add(-length)
}

type Account struct {
	ID            string       `json:"id"`
	Provider      string       `json:"provider"`
	Name          string       `json:"name"`
	Email         string       `json:"email"`
	Active        bool         `json:"active"`
	Windows       []Window     `json:"windows"`
	UpdatedAt     time.Time    `json:"updated_at"`
	Source        string       `json:"source"`
	Error         string       `json:"error,omitempty"`
	Warning       string       `json:"warning,omitempty"` // Concise recovery guidance for the dashboard.
	LoginRequired bool         `json:"login_required,omitempty"`
	Login         *LoginTarget `json:"-"` // Native profile selected by the provider, never inferred from a label.
	Stale         bool         `json:"stale,omitempty"`
	StaleReason   string       `json:"stale_reason,omitempty"`
	RetryAt       time.Time    `json:"retry_at,omitzero"`
}

type LoginTarget struct {
	Provider        string
	Directory       string
	SecureDirectory string
}

// LoginRefresher bypasses only the selected native profile's cooldown after login.
type LoginRefresher interface {
	LoginSucceeded(LoginTarget)
}

// Provider keeps authentication and data acquisition outside the terminal UI.
type Provider interface {
	Load(context.Context) ([]Account, error)
}
