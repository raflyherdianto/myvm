package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

type VM struct {
	ID       string
	Name     string
	Note     string
	Tag      int
	IsHub    bool
	Ceiling  string
	LastSeen time.Time
	Created  time.Time
}

const vmColumns = `id, name, note, tag, is_hub, ceiling, coalesce(last_seen_at, created_at), created_at`

// VMs lists the VMs that may connect, in the order they were added.
func (s *Store) VMs(ctx context.Context) ([]VM, error) {
	rows, err := s.db.Query(ctx, `SELECT `+vmColumns+` FROM vm WHERE credential_hash IS NOT NULL ORDER BY is_hub DESC, created_at, name`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[VM])
}

// AllowEnrolment stores a one-time token for a new VM. A second request for the same name
// replaces the first. It fails with ErrTaken when a connected VM already has the name.
func (s *Store) AllowEnrolment(ctx context.Context, token []byte, name string, until time.Time) error {
	return s.tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM enrolment WHERE expires_at <= now()`); err != nil {
			return err
		}
		var taken bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM vm WHERE name = $1 AND credential_hash IS NOT NULL)`, name).Scan(&taken); err != nil {
			return err
		}
		if taken {
			return ErrTaken
		}
		_, err := tx.Exec(ctx, `INSERT INTO enrolment (token_hash, name, expires_at) VALUES ($1, $2, $3)
			ON CONFLICT (name) DO UPDATE SET token_hash = $1, expires_at = $3`, token, name, until)
		return err
	})
}

// Enrol uses up a token and gives the VM its own credential.
func (s *Store) Enrol(ctx context.Context, token, credential []byte, now time.Time) (VM, error) {
	var v VM
	err := s.tx(ctx, func(tx pgx.Tx) error {
		var name string
		if err := tx.QueryRow(ctx, `DELETE FROM enrolment WHERE token_hash = $1 AND expires_at > $2 RETURNING name`, token, now).Scan(&name); err != nil {
			return err
		}
		return addVM(ctx, tx, name, false, credential, &v)
	})
	return v, translate(err)
}

// EnrolHub registers the VM that MyVM itself runs on. It may be repeated, for example after
// the agent lost its files.
func (s *Store) EnrolHub(ctx context.Context, name string, credential []byte) (VM, error) {
	var v VM
	err := s.tx(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `UPDATE vm SET credential_hash = $1 WHERE is_hub RETURNING `+vmColumns, credential).
			Scan(&v.ID, &v.Name, &v.Note, &v.Tag, &v.IsHub, &v.Ceiling, &v.LastSeen, &v.Created)
		if errors.Is(err, pgx.ErrNoRows) {
			return addVM(ctx, tx, name, true, credential, &v)
		}
		return err
	})
	return v, translate(err)
}

func addVM(ctx context.Context, tx pgx.Tx, name string, hub bool, credential []byte, v *VM) error {
	// The lock keeps two simultaneous additions from getting the same tag.
	if _, err := tx.Exec(ctx, `LOCK TABLE vm IN SHARE ROW EXCLUSIVE MODE`); err != nil {
		return err
	}
	return tx.QueryRow(ctx, `INSERT INTO vm (name, is_hub, credential_hash, tag)
		VALUES ($1, $2, $3, (SELECT coalesce(max(tag) + 1, 0) FROM vm))
		ON CONFLICT (name) DO UPDATE SET credential_hash = $3, ceiling = 'monitor', created_at = now(), last_seen_at = NULL WHERE vm.credential_hash IS NULL
		RETURNING `+vmColumns, name, hub, credential).
		Scan(&v.ID, &v.Name, &v.Note, &v.Tag, &v.IsHub, &v.Ceiling, &v.LastSeen, &v.Created)
}

func (s *Store) VMByCredential(ctx context.Context, credential []byte) (VM, error) {
	var v VM
	err := s.db.QueryRow(ctx, `SELECT `+vmColumns+` FROM vm WHERE credential_hash = $1`, credential).
		Scan(&v.ID, &v.Name, &v.Note, &v.Tag, &v.IsHub, &v.Ceiling, &v.LastSeen, &v.Created)
	return v, translate(err)
}

// DescribeVM stores what the agent says about its own VM.
func (s *Store) DescribeVM(ctx context.Context, id, note, ceiling string) error {
	return one(s.db.Exec(ctx, `UPDATE vm SET note = $2, ceiling = $3 WHERE id = $1`, id, note, ceiling))
}

// SeeVM notes that the agent is alive. It fails with ErrNotFound when the credential was
// revoked or replaced in the meantime.
func (s *Store) SeeVM(ctx context.Context, credential []byte, at time.Time) error {
	return one(s.db.Exec(ctx, `UPDATE vm SET last_seen_at = $2 WHERE credential_hash = $1`, credential, at))
}

func (s *Store) RevokeVM(ctx context.Context, name string) error {
	return one(s.db.Exec(ctx, `UPDATE vm SET credential_hash = NULL WHERE name = $1 AND credential_hash IS NOT NULL`, name))
}

type AuditEntry struct {
	ID      int64
	At      time.Time
	Action  string
	Subject string
	VM      *string
	Device  string
	IP      string
	OK      bool
	Unknown bool // it was sent, but no result came back
}

func (s *Store) Record(ctx context.Context, e AuditEntry) error {
	_, err := s.db.Exec(ctx, `INSERT INTO audit (action, subject, vm, device, ip, ok) VALUES ($1, $2, $3, $4, $5, $6)`,
		e.Action, e.Subject, e.VM, e.Device, e.IP, e.OK)
	return err
}

// RecordStart writes an action down before it is sent. RecordResult adds how it ended.
func (s *Store) RecordStart(ctx context.Context, e AuditEntry) (int64, error) {
	var id int64
	err := s.db.QueryRow(ctx, `INSERT INTO audit (action, subject, vm, device, ip, ok, asked) VALUES ($1, $2, $3, $4, $5, false, true) RETURNING id`,
		e.Action, e.Subject, e.VM, e.Device, e.IP).Scan(&id)
	return id, err
}

func (s *Store) RecordResult(ctx context.Context, id int64, ok bool) error {
	return one(s.db.Exec(ctx, `INSERT INTO audit (action, subject, vm, device, ip, ok, about)
		SELECT action, subject, vm, device, ip, $2, id FROM audit WHERE id = $1 AND asked`, id, ok))
}

func (s *Store) Audit(ctx context.Context, limit int) ([]AuditEntry, error) {
	rows, err := s.db.Query(ctx, `SELECT id, at, action, subject, vm, device, ip, ok, asked FROM audit a
		WHERE NOT EXISTS (SELECT FROM audit r WHERE r.about = a.id) ORDER BY id DESC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[AuditEntry])
}
