package db

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// Heartbeat is a check-in from a field user's app.
type Heartbeat struct {
	Platform     string `json:"platform"`
	AppVersion   string `json:"app_version"`
	NetworkType  string `json:"network_type"`
	QueuedAlerts int    `json:"queued_alerts"`
	BatteryPct   *int   `json:"battery_pct"`
}

// RecordHeartbeat upserts the caller's latest check-in.
func RecordHeartbeat(ctx context.Context, userID uuid.UUID, hb Heartbeat) error {
	_, err := Pool.Exec(ctx, `
		UPSERT INTO field_presence (user_id, last_seen_at, platform, app_version, network_type, queued_alerts, battery_pct, updated_at)
		VALUES ($1, now(), NULLIF($2, ''), NULLIF($3, ''), NULLIF($4, ''), $5, $6, now())`,
		userID, hb.Platform, hb.AppVersion, hb.NetworkType, hb.QueuedAlerts, hb.BatteryPct)
	return err
}

// FieldSummary describes how recently field devices have checked in.
type FieldSummary struct {
	Total         int            `json:"total"`
	Online        int            `json:"online"`        // checked in within the online window
	Recent        int            `json:"recent"`        // within 24 h
	Stale         int            `json:"stale"`         // within 7 days
	Dormant       int            `json:"dormant"`       // older
	QueuedAlerts  int            `json:"queued_alerts"` // reports waiting on devices to sync
	LastCheckIn   *time.Time     `json:"last_check_in"`
	OnlineWindow  string         `json:"online_window"`
	ByNetwork     map[string]int `json:"by_network"`
	ByState       []StateCount   `json:"by_state"`
	RegisteredDev int            `json:"registered_devices"` // hardware-bound devices (onboarding)
}

// StateCount is the number of field devices online per state.
type StateCount struct {
	State  string `json:"state"`
	Online int    `json:"online"`
	Total  int    `json:"total"`
}

// OnlineWindow is how recent a check-in must be to count as online (the app
// sends one every 5 minutes, so three missed check-ins mark a device offline).
const OnlineWindow = 15 * time.Minute

const onlineWindowSQL = "INTERVAL '15 minutes'"

// FieldPresenceSummary aggregates field check-ins.
func FieldPresenceSummary(ctx context.Context) (*FieldSummary, error) {
	s := &FieldSummary{ByNetwork: map[string]int{}, ByState: []StateCount{}, OnlineWindow: "15 minutes"}
	err := Pool.QueryRow(ctx, `
		SELECT count(*),
		       count(*) FILTER (WHERE last_seen_at > now() - `+onlineWindowSQL+`),
		       count(*) FILTER (WHERE last_seen_at <= now() - `+onlineWindowSQL+` AND last_seen_at > now() - INTERVAL '24 hours'),
		       count(*) FILTER (WHERE last_seen_at <= now() - INTERVAL '24 hours' AND last_seen_at > now() - INTERVAL '7 days'),
		       count(*) FILTER (WHERE last_seen_at <= now() - INTERVAL '7 days'),
		       COALESCE(sum(queued_alerts) FILTER (WHERE last_seen_at > now() - INTERVAL '7 days'), 0),
		       max(last_seen_at)
		FROM field_presence`).
		Scan(&s.Total, &s.Online, &s.Recent, &s.Stale, &s.Dormant, &s.QueuedAlerts, &s.LastCheckIn)
	if err != nil {
		return nil, err
	}

	rows, err := Pool.Query(ctx, `
		SELECT COALESCE(network_type, 'unknown'), count(*)
		FROM field_presence WHERE last_seen_at > now() - `+onlineWindowSQL+`
		GROUP BY 1`)
	if err == nil {
		for rows.Next() {
			var k string
			var n int
			if rows.Scan(&k, &n) == nil {
				s.ByNetwork[k] = n
			}
		}
		rows.Close()
	}

	rows, err = Pool.Query(ctx, `
		SELECT COALESCE(st.name, 'Unassigned'),
		       count(*) FILTER (WHERE fp.last_seen_at > now() - `+onlineWindowSQL+`),
		       count(*)
		FROM field_presence fp
		JOIN users u ON u.id = fp.user_id
		LEFT JOIN states st ON st.id = u.state_id
		WHERE fp.last_seen_at > now() - INTERVAL '7 days'
		GROUP BY 1
		ORDER BY 2 DESC, 3 DESC
		LIMIT 37`)
	if err == nil {
		for rows.Next() {
			var c StateCount
			if rows.Scan(&c.State, &c.Online, &c.Total) == nil {
				s.ByState = append(s.ByState, c)
			}
		}
		rows.Close()
	}

	_ = Pool.QueryRow(ctx, `SELECT count(*) FROM devices WHERE status = 'ACTIVE'`).Scan(&s.RegisteredDev)
	return s, nil
}

// AnalysisBacklog summarises automated analysis over the last 24 hours.
type AnalysisBacklog struct {
	Received         int        `json:"received"`
	Analysed         int        `json:"analysed"`
	Awaiting         int        `json:"awaiting"`
	OldestAwaiting   *time.Time `json:"oldest_awaiting"`
	MedianLatencySec *float64   `json:"median_latency_sec"`
	P95LatencySec    *float64   `json:"p95_latency_sec"`
	LastAnalysedAt   *time.Time `json:"last_analysed_at"`
}

// GetAnalysisBacklog reads analysis progress from the alerts table.
func GetAnalysisBacklog(ctx context.Context) (*AnalysisBacklog, error) {
	b := &AnalysisBacklog{}
	err := Pool.QueryRow(ctx, `
		SELECT count(*),
		       count(*) FILTER (WHERE analysed_at IS NOT NULL),
		       count(*) FILTER (WHERE analysed_at IS NULL),
		       min(created_at) FILTER (WHERE analysed_at IS NULL),
		       max(analysed_at)
		FROM alerts
		WHERE created_at > now() - INTERVAL '24 hours'`).
		Scan(&b.Received, &b.Analysed, &b.Awaiting, &b.OldestAwaiting, &b.LastAnalysedAt)
	if err != nil {
		return nil, err
	}
	err = Pool.QueryRow(ctx, `
		SELECT percentile_cont(0.5) WITHIN GROUP (ORDER BY lat),
		       percentile_cont(0.95) WITHIN GROUP (ORDER BY lat)
		FROM (
			SELECT EXTRACT(EPOCH FROM (analysed_at - created_at))::FLOAT8 AS lat
			FROM alerts
			WHERE created_at > now() - INTERVAL '24 hours' AND analysed_at IS NOT NULL
		) t`).Scan(&b.MedianLatencySec, &b.P95LatencySec)
	return b, err
}
