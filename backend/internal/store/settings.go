package store

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// Settings are what the admin chose on the settings page. The token and the addresses are
// encrypted, because whoever has them can send messages in the admin's name.
type Settings struct {
	Lang          string
	TelegramOn    bool
	TelegramToken []byte
	TelegramChat  string
	WebhookOn     bool
	WebhookURL    []byte
	HeartbeatURL  []byte
	LimitDisk     int
	LimitRAM      int
	LimitCPU      int
	LogDays       int
}

const settingColumns = `lang, telegram_on, telegram_token, telegram_chat, webhook_on, webhook_url, heartbeat_url, limit_disk, limit_ram, limit_cpu, log_days`

func readSettings(ctx context.Context, db interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, more string) (Settings, error) {
	rows, err := db.Query(ctx, `SELECT `+settingColumns+` FROM setting`+more)
	if err != nil {
		return Settings{}, err
	}
	v, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[Settings])
	return v, translate(err)
}

func (s *Store) Settings(ctx context.Context) (Settings, error) { return readSettings(ctx, s.db, "") }

// ChangeSettings lets change edit the settings. Two changes at the same time do not undo
// each other. Nothing is saved when change returns an error.
func (s *Store) ChangeSettings(ctx context.Context, change func(*Settings) error) error {
	return s.tx(ctx, func(tx pgx.Tx) error {
		v, err := readSettings(ctx, tx, " FOR UPDATE")
		if err != nil {
			return err
		}
		if err := change(&v); err != nil {
			return err
		}
		return one(tx.Exec(ctx, `UPDATE setting SET (`+settingColumns+`) = ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`,
			v.Lang, v.TelegramOn, v.TelegramToken, v.TelegramChat, v.WebhookOn, v.WebhookURL, v.HeartbeatURL, v.LimitDisk, v.LimitRAM, v.LimitCPU, v.LogDays))
	})
}
