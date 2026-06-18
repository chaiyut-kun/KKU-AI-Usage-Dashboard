package storage

import (
	"database/sql"
	"time"

	"ai-usage-dashboard/internal/model"
)

// ModelSummary holds per-model aggregated stats for today.
type ModelSummary struct {
	Model       string
	TotalTokens int
	Requests    int
}

// QuotaSnapshot is the latest quota reading from the API.
type QuotaSnapshot struct {
	DailyQuota  int
	DailyUsed   int
	DailyRemain int
	UpdatedAt   time.Time
}

// InsertEvent persists a telemetry event to the database.
func (d *DB) InsertEvent(e model.Event) error {
	_, err := d.db.Exec(`
		INSERT INTO usage_events
			(ts, model, prompt, completion, total,
			 daily_quota, daily_used, daily_remain, latency_ms)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
	`,
		e.Time.UTC(), e.Model,
		e.Usage.PromptTokens, e.Usage.CompletionTokens, e.Usage.TotalTokens,
		e.Quota.DailyQuota, e.Quota.DailyUsed, e.Quota.DailyRemain,
		e.Latency.Milliseconds(),
	)
	return err
}

// SummaryByModel returns today's token totals grouped by model, sorted by usage desc.
func (d *DB) SummaryByModel() ([]ModelSummary, error) {
	rows, err := d.db.Query(`
		SELECT model, COALESCE(SUM(total), 0), COUNT(*)
		FROM usage_events
		WHERE DATE(ts) = DATE('now')
		GROUP BY model
		ORDER BY SUM(total) DESC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []ModelSummary
	for rows.Next() {
		var s ModelSummary
		if err := rows.Scan(&s.Model, &s.TotalTokens, &s.Requests); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// RecentEvents returns the last n events, newest first.
func (d *DB) RecentEvents(n int) ([]model.Event, error) {
	rows, err := d.db.Query(`
		SELECT ts, model, prompt, completion, total,
		       daily_quota, daily_used, daily_remain, latency_ms
		FROM usage_events
		ORDER BY ts DESC
		LIMIT ?
	`, n)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []model.Event
	for rows.Next() {
		var e model.Event
		var latMs int64
		if err := rows.Scan(
			&e.Time, &e.Model,
			&e.Usage.PromptTokens, &e.Usage.CompletionTokens, &e.Usage.TotalTokens,
			&e.Quota.DailyQuota, &e.Quota.DailyUsed, &e.Quota.DailyRemain,
			&latMs,
		); err != nil {
			return nil, err
		}
		e.Latency = time.Duration(latMs) * time.Millisecond
		out = append(out, e)
	}
	return out, rows.Err()
}

// TodayStats returns aggregate totals for the current calendar day.
func (d *DB) TodayStats() (totalTokens, totalRequests int, avgLatencyMs float64, err error) {
	row := d.db.QueryRow(`
		SELECT COALESCE(SUM(total), 0), COUNT(*), COALESCE(AVG(latency_ms), 0.0)
		FROM usage_events
		WHERE DATE(ts) = DATE('now')
	`)
	err = row.Scan(&totalTokens, &totalRequests, &avgLatencyMs)
	return
}

// LatestQuota returns the most recent quota snapshot across all events.
func (d *DB) LatestQuota() (QuotaSnapshot, error) {
	var q QuotaSnapshot
	row := d.db.QueryRow(`
		SELECT ts, daily_quota, daily_used, daily_remain
		FROM usage_events
		ORDER BY ts DESC
		LIMIT 1
	`)
	err := row.Scan(&q.UpdatedAt, &q.DailyQuota, &q.DailyUsed, &q.DailyRemain)
	if err == sql.ErrNoRows {
		return q, nil // no data yet — return zero value
	}
	return q, err
}
