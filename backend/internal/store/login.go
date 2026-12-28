package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

type Admin struct {
	Username     string
	PasswordHash string
	TOTPSecret   []byte // encrypted
	TOTPStep     int64
}

func (s *Store) Admin(ctx context.Context) (Admin, error) {
	var a Admin
	err := s.db.QueryRow(ctx, `SELECT username, password_hash, totp_secret, totp_step FROM admin`).
		Scan(&a.Username, &a.PasswordHash, &a.TOTPSecret, &a.TOTPStep)
	return a, translate(err)
}

// CreateAdmin fails with ErrTaken when an admin already exists.
func (s *Store) CreateAdmin(ctx context.Context, a Admin) error {
	_, err := s.db.Exec(ctx, `INSERT INTO admin (username, password_hash, totp_secret, totp_step) VALUES ($1, $2, $3, $4)`,
		a.Username, a.PasswordHash, a.TOTPSecret, a.TOTPStep)
	return translate(err)
}

// ReplaceAdmin changes the login and ends every session and device trust that existed.
func (s *Store) ReplaceAdmin(ctx context.Context, a Admin) error {
	return s.tx(ctx, func(tx pgx.Tx) error {
		if err := one(tx.Exec(ctx, `UPDATE admin SET username = $1, password_hash = $2, totp_secret = $3, totp_step = $4, updated_at = now()`,
			a.Username, a.PasswordHash, a.TOTPSecret, a.TOTPStep)); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `DELETE FROM trusted_device`) // sessions go with it
		return err
	})
}

// UseCode marks a code as used. It fails with ErrNotFound when another login was faster.
func (s *Store) UseCode(ctx context.Context, step int64) error {
	return one(s.db.Exec(ctx, `UPDATE admin SET totp_step = $1 WHERE totp_step < $1`, step))
}

type Block struct {
	Fails     int
	Level     int
	LastTry   time.Time
	Until     time.Time // zero when not blocked
	Permanent bool
}

// ChangeBlock applies change to the counter of a source. Simultaneous calls wait for each
// other, so parallel guesses cannot slip past the limit.
func (s *Store) ChangeBlock(ctx context.Context, source string, change func(Block) Block) (Block, error) {
	var b Block
	err := s.tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO login_block (source) VALUES ($1) ON CONFLICT DO NOTHING`, source); err != nil {
			return err
		}
		var until *time.Time
		if err := tx.QueryRow(ctx, `SELECT fails, level, last_try_at, blocked_until, permanent FROM login_block WHERE source = $1 FOR UPDATE`, source).
			Scan(&b.Fails, &b.Level, &b.LastTry, &until, &b.Permanent); err != nil {
			return err
		}
		if until != nil {
			b.Until = *until
		}
		b = change(b)
		until = nil
		if !b.Until.IsZero() {
			until = &b.Until
		}
		_, err := tx.Exec(ctx, `UPDATE login_block SET fails = $2, level = $3, last_try_at = $4, blocked_until = $5, permanent = $6 WHERE source = $1`,
			source, b.Fails, b.Level, b.LastTry, until, b.Permanent)
		return err
	})
	return b, err
}

func (s *Store) Block(ctx context.Context, source string) (Block, error) {
	var b Block
	var until *time.Time
	err := s.db.QueryRow(ctx, `SELECT fails, level, last_try_at, blocked_until, permanent FROM login_block WHERE source = $1`, source).
		Scan(&b.Fails, &b.Level, &b.LastTry, &until, &b.Permanent)
	if until != nil {
		b.Until = *until
	}
	return b, translate(err)
}

func (s *Store) ClearBlock(ctx context.Context, source string) error {
	return one(s.db.Exec(ctx, `DELETE FROM login_block WHERE source = $1`, source))
}

func (s *Store) ClearBlocks(ctx context.Context) (int64, error) {
	tag, err := s.db.Exec(ctx, `DELETE FROM login_block`)
	return tag.RowsAffected(), err
}

// DropOldBlocks forgets counters that no longer matter.
func (s *Store) DropOldBlocks(ctx context.Context, before time.Time) error {
	_, err := s.db.Exec(ctx, `DELETE FROM login_block WHERE NOT permanent AND last_try_at < $1 AND coalesce(blocked_until, $1) <= $1`, before)
	return err
}

type Device struct {
	ID       string
	Label    string
	LastUsed time.Time
}

// OpenSession stores a new session. The device keeps its trust when it had any.
func (s *Store) OpenSession(ctx context.Context, session, device []byte, label string, until time.Time) error {
	return s.tx(ctx, func(tx pgx.Tx) error {
		var id string
		if err := tx.QueryRow(ctx, `INSERT INTO trusted_device (token_hash, label) VALUES ($1, $2)
			ON CONFLICT (token_hash) DO UPDATE SET label = $2, last_used_at = now() RETURNING id`, device, label).Scan(&id); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO session (token_hash, device_id, expires_at) VALUES ($1, $2, $3)`, session, id, until)
		return err
	})
}

// Session returns the device of a valid session and notes its use, at most once a minute.
func (s *Store) Session(ctx context.Context, session []byte, now, idleSince time.Time) (Device, error) {
	var d Device
	var used time.Time
	err := s.db.QueryRow(ctx, `SELECT d.id, d.label, s.last_used_at FROM session s JOIN trusted_device d ON d.id = s.device_id
		WHERE s.token_hash = $1 AND s.expires_at > $2 AND s.last_used_at > $3`, session, now, idleSince).Scan(&d.ID, &d.Label, &used)
	if err != nil {
		return d, translate(err)
	}
	if d.LastUsed = now; now.Sub(used) > time.Minute {
		_, err = s.db.Exec(ctx, `WITH s AS (UPDATE session SET last_used_at = $2 WHERE token_hash = $1 RETURNING device_id)
			UPDATE trusted_device SET last_used_at = $2 WHERE id IN (SELECT device_id FROM s)`, session, now)
	}
	return d, err
}

func (s *Store) CloseSession(ctx context.Context, session []byte) error {
	_, err := s.db.Exec(ctx, `DELETE FROM session WHERE token_hash = $1`, session)
	return err
}

func (s *Store) DropOldSessions(ctx context.Context, now, idleSince time.Time) error {
	_, err := s.db.Exec(ctx, `DELETE FROM session WHERE expires_at <= $1 OR last_used_at <= $2`, now, idleSince)
	return err
}

func (s *Store) DeviceByToken(ctx context.Context, token []byte) (Device, error) {
	var d Device
	err := s.db.QueryRow(ctx, `SELECT id, label, last_used_at FROM trusted_device WHERE token_hash = $1`, token).Scan(&d.ID, &d.Label, &d.LastUsed)
	return d, translate(err)
}

func (s *Store) Devices(ctx context.Context) ([]Device, error) {
	rows, err := s.db.Query(ctx, `SELECT id, label, last_used_at FROM trusted_device ORDER BY last_used_at DESC`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Device])
}

// ForgetDevice also ends the sessions of the device. It returns the name of the device.
func (s *Store) ForgetDevice(ctx context.Context, id string) (string, error) {
	var label string
	err := s.db.QueryRow(ctx, `DELETE FROM trusted_device WHERE id::text = $1 RETURNING label`, id).Scan(&label)
	return label, translate(err)
}
