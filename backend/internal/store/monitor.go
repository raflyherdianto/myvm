package store

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5"

	"myvm/internal/wire"
)

const (
	KeepMinutes = 7 * 24 * time.Hour // use per minute
	KeepHours   = 90 * 24 * time.Hour

	// A container that restarts all day would otherwise fill the disk with the same log.
	keepStopsPerContainer = 50
	keepStopsPerVM        = 2000
)

// Stop is a stored container stop without its logs.
type Stop struct {
	ID          int64
	VMID        string
	ContainerID string
	Name        string
	Image       string
	At          time.Time
	Reason      string
	ExitCode    int
	RAMLimitMB  *int64
}

const stopColumns = `id, vm_id, container_id, name, image, at, reason, exit_code, ram_limit_mb`

// AddStop stores a stop. It returns false when the same stop is already stored.
func (s *Store) AddStop(ctx context.Context, vmID, key string, w wire.Stop) (Stop, bool, error) {
	logs, err := json.Marshal(w.Logs)
	if err != nil {
		return Stop{}, false, err
	}
	ram, err := json.Marshal(w.RAM)
	if err != nil {
		return Stop{}, false, err
	}
	v := Stop{
		VMID: vmID, ContainerID: w.ContainerID, Name: w.Name, Image: w.Image,
		At: time.UnixMilli(w.At), Reason: w.Reason, ExitCode: w.ExitCode,
	}
	if w.RAMLimitMB > 0 {
		v.RAMLimitMB = &w.RAMLimitMB
	}
	err = s.db.QueryRow(ctx, `INSERT INTO stop (vm_id, key, container_id, name, image, at, reason, exit_code, ram_limit_mb, logs, ram, log_error)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10::text::json, $11::text::json, $12) ON CONFLICT (vm_id, key) DO NOTHING RETURNING id`,
		vmID, key, v.ContainerID, v.Name, v.Image, v.At, v.Reason, v.ExitCode, v.RAMLimitMB, string(logs), string(ram), w.LogError).Scan(&v.ID)
	if err = translate(err); err == ErrNotFound {
		return Stop{}, false, nil
	}
	return v, err == nil, err
}

// LastStops returns the newest stop of every container name, with the end of its log.
func (s *Store) LastStops(ctx context.Context, since time.Time, lines int) ([]Stop, [][]wire.Line, error) {
	// First which stops, then their logs. In one step PostgreSQL reads the logs of every stop.
	rows, err := s.db.Query(ctx, `WITH newest AS MATERIALIZED (
			SELECT DISTINCT ON (vm_id, name) id FROM stop WHERE at > $1 ORDER BY vm_id, name, at DESC, id DESC)
		SELECT `+stopColumns+`,
			(SELECT coalesce(json_agg(line ORDER BY n), '[]') FROM (
				SELECT line, n FROM json_array_elements(logs) WITH ORDINALITY AS l (line, n) ORDER BY n DESC LIMIT $2) AS last)::text
		FROM newest JOIN stop USING (id)`, since, lines)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var stops []Stop
	var ends [][]wire.Line
	for rows.Next() {
		var v Stop
		var raw string
		if err := rows.Scan(&v.ID, &v.VMID, &v.ContainerID, &v.Name, &v.Image, &v.At, &v.Reason, &v.ExitCode, &v.RAMLimitMB, &raw); err != nil {
			return nil, nil, err
		}
		var end []wire.Line
		if err := json.Unmarshal([]byte(raw), &end); err != nil {
			return nil, nil, err
		}
		stops, ends = append(stops, v), append(ends, end)
	}
	return stops, ends, rows.Err()
}

// Stops lists the stops of one container name, newest first.
func (s *Store) Stops(ctx context.Context, vmID, name string, since time.Time) ([]Stop, error) {
	rows, err := s.db.Query(ctx, `SELECT `+stopColumns+` FROM stop WHERE vm_id = $1 AND name = $2 AND at > $3
		ORDER BY at DESC, id DESC LIMIT $4`, vmID, name, since, keepStopsPerContainer)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Stop])
}

// StopLog returns the logs and the memory use of one stop as JSON.
func (s *Store) StopLog(ctx context.Context, id int64) (logs, ram json.RawMessage, logError string, err error) {
	var l, r string
	err = s.db.QueryRow(ctx, `SELECT logs::text, ram::text, log_error FROM stop WHERE id = $1`, id).Scan(&l, &r, &logError)
	return json.RawMessage(l), json.RawMessage(r), logError, translate(err)
}

func (s *Store) AddMinute(ctx context.Context, vmID string, m wire.Minute) error {
	_, err := s.db.Exec(ctx, `INSERT INTO usage_minute (vm_id, at, cpu, ram, disk) VALUES ($1, $2, $3, $4, $5) ON CONFLICT DO NOTHING`,
		vmID, time.UnixMilli(m.At), m.CPU, m.RAM, m.Disk)
	return err
}

// Use is the average during one step of a chart. Empty steps are left out.
type Use struct {
	Step     int
	CPU, RAM float64
}

// Usage averages the use of a VM over steps of equal length, counted from the start.
func (s *Store) Usage(ctx context.Context, vmID string, from time.Time, step time.Duration, steps int) ([]Use, error) {
	// Minutes older than this may be gone, but by then their hours are complete.
	minutes := time.Now().Add(time.Hour - KeepMinutes).Truncate(time.Hour)
	if from.After(minutes) {
		minutes = from
	}
	rows, err := s.db.Query(ctx, `SELECT floor(extract(epoch FROM at - $2::timestamptz) / $3::float8)::int AS step,
			sum(cpu * n)::float8 / sum(n), sum(ram * n)::float8 / sum(n)
		FROM (SELECT at, cpu::float8, ram::float8, n FROM usage_hour WHERE vm_id = $1 AND at >= $2 AND at < $5
			UNION ALL SELECT at, cpu, ram, 1 FROM usage_minute WHERE vm_id = $1 AND at >= $5 AND at < $4) AS u
		GROUP BY step ORDER BY step`,
		vmID, from, step.Seconds(), from.Add(step*time.Duration(steps)), minutes)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Use])
}

func (s *Store) SaveBeat(ctx context.Context, vmID string, b wire.Beat) error {
	raw, err := json.Marshal(b)
	if err != nil {
		return err
	}
	return one(s.db.Exec(ctx, `UPDATE vm SET beat = $2::text::json WHERE id = $1`, vmID, string(raw)))
}

func (s *Store) Beats(ctx context.Context) (map[string]*wire.Beat, error) {
	rows, err := s.db.Query(ctx, `SELECT id, beat::text FROM vm WHERE beat IS NOT NULL AND credential_hash IS NOT NULL`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]*wire.Beat{}
	for rows.Next() {
		var id, raw string
		if err := rows.Scan(&id, &raw); err != nil {
			return nil, err
		}
		b := &wire.Beat{}
		if err := json.Unmarshal([]byte(raw), b); err != nil {
			return nil, err
		}
		out[id] = b
	}
	return out, rows.Err()
}

// TidyMonitor sums minutes up into hours, and deletes history that is older than promised or
// more than anyone reads. It works on whole hours, so that an hour is never made of the few
// minutes that were left of it. Minutes that an agent delivers late improve their hour.
func (s *Store) TidyMonitor(ctx context.Context, now time.Time, keepLogs time.Duration) error {
	for _, q := range []struct {
		sql string
		at  time.Time
	}{
		{`INSERT INTO usage_hour (vm_id, at, cpu, ram, disk, n)
			SELECT vm_id, date_trunc('hour', at, 'UTC') AS hour, avg(cpu), avg(ram), avg(disk), count(*) FROM usage_minute WHERE at < $1 GROUP BY vm_id, hour
			ON CONFLICT (vm_id, at) DO UPDATE SET cpu = excluded.cpu, ram = excluded.ram, disk = excluded.disk, n = excluded.n WHERE excluded.n > usage_hour.n`,
			now.Truncate(time.Hour)},
		{`DELETE FROM usage_minute WHERE at < $1`, now.Add(-KeepMinutes).Truncate(time.Hour)},
		{`DELETE FROM usage_hour WHERE at < $1`, now.Add(-KeepHours)},
		{`DELETE FROM alert WHERE resolved_at < $1`, now.Add(-KeepAlerts)},
		{`DELETE FROM stop WHERE at < $1`, now.Add(-keepLogs)},
	} {
		if _, err := s.db.Exec(ctx, q.sql, q.at); err != nil {
			return err
		}
	}
	_, err := s.db.Exec(ctx, `DELETE FROM stop USING (
			SELECT id, row_number() OVER (PARTITION BY vm_id, name ORDER BY at DESC, id DESC) AS of_container,
				row_number() OVER (PARTITION BY vm_id ORDER BY at DESC, id DESC) AS of_vm FROM stop
		) AS n WHERE n.id = stop.id AND (n.of_container > $1 OR n.of_vm > $2)`, keepStopsPerContainer, keepStopsPerVM)
	return err
}
