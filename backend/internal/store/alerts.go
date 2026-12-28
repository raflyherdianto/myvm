package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// KeepAlerts is how long alerts that have ended are kept.
const KeepAlerts = 90 * 24 * time.Hour

// Alert is a problem that is or was going on. Note says that a container did not stay down:
// "back" means Docker started it again, "gone" means it was removed at once.
type Alert struct {
	ID         int64
	VMID       string
	VM         string
	Kind       string
	Subject    string
	Reason     string
	Value      *float64
	Note       string
	At         time.Time
	ResolvedAt *time.Time
	SentTo     []string
	FailedTo   []string
}

const alertColumns = `a.id, a.vm_id, v.name, a.kind, a.subject, a.reason, a.value, a.note, a.at, a.resolved_at, a.sent_to, a.failed_to`

// Alerts lists every open alert, and after them the newest ones that have ended.
func (s *Store) Alerts(ctx context.Context, ended int) ([]Alert, error) {
	rows, err := s.db.Query(ctx, `(SELECT `+alertColumns+` FROM alert a JOIN vm v ON v.id = a.vm_id WHERE a.resolved_at IS NULL ORDER BY a.at DESC, a.id DESC)
		UNION ALL (SELECT `+alertColumns+` FROM alert a JOIN vm v ON v.id = a.vm_id WHERE a.resolved_at IS NOT NULL ORDER BY a.at DESC, a.id DESC LIMIT $1)`, ended)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Alert])
}

// NewProblems lists the stops with an error that no alert was made for yet.
func (s *Store) NewProblems(ctx context.Context) ([]Stop, error) {
	rows, err := s.db.Query(ctx, `SELECT `+stopColumns+` FROM stop WHERE NOT alerted AND reason IN ('oom', 'crash') ORDER BY id LIMIT 500`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Stop])
}

// StopSeen notes that a stop needs no alert of its own.
func (s *Store) StopSeen(ctx context.Context, id int64) error {
	_, err := s.db.Exec(ctx, `UPDATE stop SET alerted = true WHERE id = $1`, id)
	return err
}

// LastTold returns when the last message about something was made, or the zero time.
func (s *Store) LastTold(ctx context.Context, vmID, kind, subject string) (time.Time, error) {
	var at *time.Time
	err := s.db.QueryRow(ctx, `SELECT max(told_at) FROM alert WHERE vm_id = $1 AND kind = $2 AND subject = $3`, vmID, kind, subject).Scan(&at)
	if err != nil || at == nil {
		return time.Time{}, err
	}
	return *at, nil
}

// Tell says whether to make a message, and for which channels. Without channels the alert
// is still shown on the page.
type Tell struct {
	Do       bool
	Channels []string
	Now      time.Time
	Wait     time.Duration // so that events close together share one message
}

func (t Tell) at() *time.Time {
	if !t.Do {
		return nil
	}
	return &t.Now
}

func (t Tell) add(ctx context.Context, tx pgx.Tx, alert int64, over bool) error {
	if !t.Do || len(t.Channels) == 0 {
		return nil
	}
	_, err := tx.Exec(ctx, `INSERT INTO notice (alert_id, over, channel, created_at, next_at) SELECT $1, $2, unnest($3::text[]), $4, $5`,
		alert, over, t.Channels, t.Now, t.Now.Add(t.Wait))
	return err
}

// OpenAlert stores a new alert. stop is the container stop that caused it, or 0.
func (s *Store) OpenAlert(ctx context.Context, a Alert, stop int64, tell Tell) (Alert, error) {
	err := s.tx(ctx, func(tx pgx.Tx) error {
		if stop != 0 {
			if _, err := tx.Exec(ctx, `UPDATE stop SET alerted = true WHERE id = $1`, stop); err != nil {
				return err
			}
		}
		if err := tx.QueryRow(ctx, `INSERT INTO alert (vm_id, kind, subject, reason, value, note, at, resolved_at, told_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9) RETURNING id`,
			a.VMID, a.Kind, a.Subject, a.Reason, a.Value, a.Note, a.At, a.ResolvedAt, tell.at()).Scan(&a.ID); err != nil {
			return err
		}
		return tell.add(ctx, tx, a.ID, false)
	})
	return a, translate(err)
}

// CloseAlert ends an alert.
func (s *Store) CloseAlert(ctx context.Context, id int64, tell Tell) error {
	return s.tx(ctx, func(tx pgx.Tx) error {
		if err := one(tx.Exec(ctx, `UPDATE alert SET resolved_at = greatest(at, $2) WHERE id = $1 AND resolved_at IS NULL`, id, tell.Now)); err != nil {
			return err
		}
		return tell.add(ctx, tx, id, true)
	})
}

// StayedDown changes an alert about a container that Docker started again: now it is down.
func (s *Store) StayedDown(ctx context.Context, id int64, tell Tell) error {
	return s.tx(ctx, func(tx pgx.Tx) error {
		if err := one(tx.Exec(ctx, `UPDATE alert SET note = '', told_at = coalesce($2, told_at) WHERE id = $1`, id, tell.at())); err != nil {
			return err
		}
		return tell.add(ctx, tx, id, false)
	})
}

// Notice is a message that still has to be sent.
type Notice struct {
	ID        int64
	Over      bool
	Tries     int
	CreatedAt time.Time
	Alert     Alert
}

// DueNotices lists what has to be sent through a channel now, oldest first.
func (s *Store) DueNotices(ctx context.Context, channel string, now time.Time, limit int) ([]Notice, error) {
	rows, err := s.db.Query(ctx, `SELECT n.id, n.over, n.tries, n.created_at, `+alertColumns+`
		FROM notice n JOIN alert a ON a.id = n.alert_id JOIN vm v ON v.id = a.vm_id
		WHERE n.channel = $1 AND n.next_at <= $2 ORDER BY n.id LIMIT $3`, channel, now, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (n Notice, err error) {
		a := &n.Alert
		err = r.Scan(&n.ID, &n.Over, &n.Tries, &n.CreatedAt,
			&a.ID, &a.VMID, &a.VM, &a.Kind, &a.Subject, &a.Reason, &a.Value, &a.Note, &a.At, &a.ResolvedAt, &a.SentTo, &a.FailedTo)
		return n, err
	})
}

// FinishNotices removes messages that were sent, or that cannot be sent, and notes that on
// their alerts.
func (s *Store) FinishNotices(ctx context.Context, ids []int64, channel string, sent bool) error {
	column := "failed_to"
	if sent {
		column = "sent_to"
	}
	_, err := s.db.Exec(ctx, `WITH gone AS (DELETE FROM notice WHERE id = ANY($1) RETURNING alert_id, over)
		UPDATE alert SET `+column+` = array_append(`+column+`, $2)
		WHERE id IN (SELECT alert_id FROM gone WHERE NOT over) AND NOT $2 = ANY(`+column+`)`, ids, channel)
	return err
}

func (s *Store) PostponeNotices(ctx context.Context, ids []int64, until time.Time) error {
	_, err := s.db.Exec(ctx, `UPDATE notice SET tries = tries + 1, next_at = $2 WHERE id = ANY($1)`, ids, until)
	return err
}

// DropNotices forgets the messages for channels that are switched off.
func (s *Store) DropNotices(ctx context.Context, channelsOn []string) error {
	_, err := s.db.Exec(ctx, `DELETE FROM notice WHERE NOT channel = ANY($1)`, channelsOn)
	return err
}
