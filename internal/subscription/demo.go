package subscription

import (
	"context"
	"time"
)

type Demo struct{}

func (Demo) Load(context.Context) ([]Account, error) {
	now := time.Now()
	session, week := 5*time.Hour, 7*24*time.Hour
	return []Account{
		{ID: "demo-work", Provider: "Claude Code", Name: "Acme Team", Email: "you@example.com", Active: true, UpdatedAt: now, Source: "demo · sample data", Windows: []Window{
			{Label: "Current session", Used: 38, StartsAt: now.Add(2*time.Hour - session), ResetsAt: now.Add(2 * time.Hour)},
			{Label: "Current week (all models)", Used: 48, StartsAt: now.Add(4*24*time.Hour - week), ResetsAt: now.Add(4 * 24 * time.Hour)},
			{Label: "Current week (Fable)", Used: 63, StartsAt: now.Add(4*24*time.Hour - week), ResetsAt: now.Add(4 * 24 * time.Hour)},
		}},
		{ID: "demo-personal", Provider: "Codex", Name: "Personal · Pro", Email: "you@personal.dev", UpdatedAt: now, Source: "demo · sample data", Windows: []Window{
			{Label: "Current session (5h)", Used: 8, StartsAt: now.Add(4*time.Hour - session), ResetsAt: now.Add(4 * time.Hour)},
			{Label: "Current week", Used: 82, StartsAt: now.Add(2*24*time.Hour - week), ResetsAt: now.Add(2 * 24 * time.Hour)},
		}},
	}, nil
}
