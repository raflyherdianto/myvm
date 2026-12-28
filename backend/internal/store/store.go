// Package store keeps MyVM's data in PostgreSQL.
package store

import (
	"context"
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"embed"
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"
)

//go:embed migrations/*.sql
var migrations embed.FS

var (
	ErrNotFound = errors.New("not found")
	ErrTaken    = errors.New("already taken")
)

type Store struct{ db *pgxpool.Pool }

func Open(ctx context.Context, url string) (*Store, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, errors.New("the database address is not valid") // err repeats the password
	}
	cfg.MaxConns = 10
	cfg.ConnConfig.ConnectTimeout = 5 * time.Second
	cfg.ConnConfig.RuntimeParams["application_name"] = "myvm"
	cfg.ConnConfig.RuntimeParams["statement_timeout"] = "15000"
	db, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}
	s := &Store{db}
	if err := s.Ready(ctx); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() { s.db.Close() }

// Ready checks that the database answers and has the structure this version needs.
func (s *Store) Ready(ctx context.Context) error {
	var have int64
	if err := s.db.QueryRow(ctx, `SELECT coalesce(max(version_id), 0) FROM goose_db_version`).Scan(&have); err != nil {
		return fmt.Errorf("database not ready: %w", err)
	}
	if want := newest(); have < want {
		return fmt.Errorf("database is at version %d, this program needs %d: run migrate first", have, want)
	}
	return nil
}

func newest() int64 {
	files, _ := fs.Glob(migrations, "migrations/*.sql")
	var n int64
	for _, f := range files {
		if v, err := goose.NumericComponent(f); err == nil {
			n = max(n, v)
		}
	}
	return n
}

// Migrate brings the structure up to date and sets the password of the restricted account
// that the hub uses. It is safe to run again and from two places at once.
func Migrate(ctx context.Context, adminURL, appPassword string) error {
	db, err := sql.Open("pgx", adminURL)
	if err != nil {
		return errors.New("the database address is not valid")
	}
	defer db.Close()
	for try := 0; ; try++ {
		err := setAppRole(ctx, db, appPassword)
		if err == nil {
			break
		}
		// Another migration on the same server can change the account at the same moment.
		if try == 20 || !isConflict(err) {
			return fmt.Errorf("could not set up the restricted database account: %w", err)
		}
		time.Sleep(time.Duration(50*(try+1)) * time.Millisecond)
	}

	locker, err := lock.NewPostgresSessionLocker()
	if err != nil {
		return err
	}
	files, err := fs.Sub(migrations, "migrations")
	if err != nil {
		return err
	}
	provider, err := goose.NewProvider(goose.DialectPostgres, db, files, goose.WithSessionLocker(locker))
	if err != nil {
		return err
	}
	if _, err := provider.Up(ctx); err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `GRANT SELECT ON goose_db_version TO myvm_app`)
	return err
}

func setAppRole(ctx context.Context, db *sql.DB, password string) error {
	var command string
	if err := db.QueryRowContext(ctx, `SELECT format('%s ROLE myvm_app LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE PASSWORD %L',
		CASE WHEN EXISTS (SELECT FROM pg_roles WHERE rolname = 'myvm_app') THEN 'ALTER' ELSE 'CREATE' END, $1::text)`, scram(password)).Scan(&command); err != nil {
		return err
	}
	_, err := db.ExecContext(ctx, command)
	return err
}

// scram prepares the password the way PostgreSQL stores it. The password itself is never
// sent, because PostgreSQL writes failed statements to its log.
func scram(password string) string {
	const rounds = 4096
	salt := make([]byte, 16)
	rand.Read(salt)
	salted, err := pbkdf2.Key(sha256.New, password, salt, rounds, sha256.Size)
	if err != nil {
		panic(err) // only for invalid sizes
	}
	sign := func(text string) []byte {
		m := hmac.New(sha256.New, salted)
		m.Write([]byte(text))
		return m.Sum(nil)
	}
	stored := sha256.Sum256(sign("Client Key"))
	b64 := base64.StdEncoding.EncodeToString
	return fmt.Sprintf("SCRAM-SHA-256$%d:%s$%s:%s", rounds, b64(salt), b64(stored[:]), b64(sign("Server Key")))
}

func isConflict(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && (pe.Code == "XX000" || pe.Code == "42710" || pe.Code == "23505")
}

func (s *Store) tx(ctx context.Context, do func(pgx.Tx) error) error {
	return pgx.BeginFunc(ctx, s.db, do)
}

func one(tag pgconn.CommandTag, err error) error {
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return translate(err)
}

func translate(err error) error {
	var pe *pgconn.PgError
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return ErrNotFound
	case errors.As(err, &pe) && pe.Code == "23505":
		return ErrTaken
	}
	return err
}
