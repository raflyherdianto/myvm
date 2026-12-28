package alert

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"myvm/internal/store"
)

var (
	tokenShape = regexp.MustCompile(`^[0-9]{5,20}:[A-Za-z0-9_-]{30,100}$`)
	chatShape  = regexp.MustCompile(`^(-?[0-9]{1,20}|@[A-Za-z0-9_]{5,32})$`)
)

// Choice is what the settings page sends. An empty token or address means: keep the one
// that is stored.
type Choice struct {
	Lang          string `json:"lang"`
	TelegramOn    bool   `json:"telegramOn"`
	TelegramToken string `json:"telegramToken"`
	TelegramChat  string `json:"telegramChat"`
	WebhookOn     bool   `json:"webhookOn"`
	WebhookURL    string `json:"webhookUrl"`
	LimitDisk     int    `json:"limitDisk"`
	LimitRAM      int    `json:"limitRam"`
	LimitCPU      int    `json:"limitCpu"`
}

// Wrong names the field that cannot be saved like this.
type Wrong struct{ Field string }

func (w *Wrong) Error() string { return w.Field + " cannot be used" }

func (e *Engine) apply(s *store.Settings, c Choice) error {
	c.TelegramToken, c.TelegramChat, c.WebhookURL = strings.TrimSpace(c.TelegramToken), strings.TrimSpace(c.TelegramChat), strings.TrimSpace(c.WebhookURL)
	if _, ok := languages[c.Lang]; !ok {
		return &Wrong{"lang"}
	}
	for field, v := range map[string]int{"limitDisk": c.LimitDisk, "limitRam": c.LimitRAM, "limitCpu": c.LimitCPU} {
		if v < 50 || v > 99 {
			return &Wrong{field}
		}
	}
	if c.TelegramToken != "" && !tokenShape.MatchString(c.TelegramToken) || c.TelegramOn && c.TelegramToken == "" && s.TelegramToken == nil {
		return &Wrong{"telegramToken"}
	}
	if (c.TelegramOn || c.TelegramChat != "") && !chatShape.MatchString(c.TelegramChat) {
		return &Wrong{"telegramChat"}
	}
	if c.WebhookURL != "" && !GoodAddress(c.WebhookURL) || c.WebhookOn && c.WebhookURL == "" && s.WebhookURL == nil {
		return &Wrong{"webhookUrl"}
	}
	if c.TelegramToken != "" {
		s.TelegramToken = e.box.Seal([]byte(c.TelegramToken), tokenPurpose)
	}
	if c.WebhookURL != "" {
		s.WebhookURL = e.box.Seal([]byte(c.WebhookURL), webhookPurpose)
	}
	s.Lang, s.TelegramOn, s.TelegramChat, s.WebhookOn = c.Lang, c.TelegramOn, c.TelegramChat, c.WebhookOn
	s.LimitDisk, s.LimitRAM, s.LimitCPU = c.LimitDisk, c.LimitRAM, c.LimitCPU
	return nil
}

func (e *Engine) Save(ctx context.Context, c Choice) error {
	return e.store.ChangeSettings(ctx, func(s *store.Settings) error { return e.apply(s, c) })
}

// Try sends a test message with settings that are not saved yet. Why is empty for a channel
// where it worked.
func (e *Engine) Try(ctx context.Context, c Choice) (map[string]string, error) {
	set, err := e.store.Settings(ctx)
	if err != nil {
		return nil, err
	}
	if err := e.apply(&set, c); err != nil {
		return nil, err
	}
	out := map[string]string{}
	var mu sync.Mutex
	var sending sync.WaitGroup
	for _, channel := range channels(set) {
		sending.Go(func() {
			f := e.post(ctx, set, channel, languages[set.Lang].test, nil)
			mu.Lock()
			defer mu.Unlock()
			if out[channel] = ""; f != nil {
				out[channel] = f.Why
			}
		})
	}
	sending.Wait()
	return out, nil
}

type Chat struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// Chats lists who wrote to the bot lately. That is the easiest way to find a chat ID.
func (e *Engine) Chats(ctx context.Context, token string) ([]Chat, error) {
	if token = strings.TrimSpace(token); token == "" {
		set, err := e.store.Settings(ctx)
		if err != nil {
			return nil, err
		}
		stored, err := e.box.Open(set.TelegramToken, tokenPurpose)
		if err != nil {
			return nil, &Wrong{"telegramToken"}
		}
		token = string(stored)
	}
	if !tokenShape.MatchString(token) {
		return nil, &Wrong{"telegramToken"}
	}
	type chat struct {
		ID        int64  `json:"id"`
		Title     string `json:"title"`
		FirstName string `json:"first_name"`
		LastName  string `json:"last_name"`
	}
	type about struct {
		Chat *chat `json:"chat"`
	}
	var updates []struct {
		Message *about `json:"message"`
		Post    *about `json:"channel_post"`
		Member  *about `json:"my_chat_member"`
	}
	if f := e.toTelegram(ctx, token, "getUpdates", map[string]any{"limit": 100, "timeout": 0}, &updates); f != nil {
		return nil, f
	}
	out, seen := []Chat{}, map[int64]bool{}
	for i := len(updates) - 1; i >= 0; i-- {
		for _, a := range []*about{updates[i].Message, updates[i].Post, updates[i].Member} {
			if a == nil || a.Chat == nil || seen[a.Chat.ID] {
				continue
			}
			seen[a.Chat.ID] = true
			title := a.Chat.Title
			if title == "" {
				title = strings.TrimSpace(a.Chat.FirstName + " " + a.Chat.LastName)
			}
			out = append(out, Chat{ID: fmt.Sprint(a.Chat.ID), Title: title})
		}
	}
	return out[:min(len(out), 10)], nil
}

// View is what the settings page may see. It never contains a token or a whole address.
type View struct {
	Lang          string `json:"lang"`
	TelegramOn    bool   `json:"telegramOn"`
	TelegramSaved bool   `json:"telegramSaved"`
	TelegramChat  string `json:"telegramChat"`
	WebhookOn     bool   `json:"webhookOn"`
	WebhookHost   string `json:"webhookHost"`
	LimitDisk     int    `json:"limitDisk"`
	LimitRAM      int    `json:"limitRam"`
	LimitCPU      int    `json:"limitCpu"`
	LogDays       int    `json:"logDays"`
	HeartbeatHost string `json:"heartbeatHost"`
	Heartbeat     Beat   `json:"heartbeat"`
}

func (e *Engine) Show(ctx context.Context) (View, error) {
	s, err := e.store.Settings(ctx)
	if err != nil {
		return View{}, err
	}
	e.mu.Lock()
	beat := e.beat
	e.mu.Unlock()
	return View{
		Lang: s.Lang, TelegramOn: s.TelegramOn, TelegramSaved: s.TelegramToken != nil, TelegramChat: s.TelegramChat,
		WebhookOn: s.WebhookOn, WebhookHost: e.host(s.WebhookURL, webhookPurpose), HeartbeatHost: e.host(s.HeartbeatURL, heartbeatPurpose), Heartbeat: beat,
		LimitDisk: s.LimitDisk, LimitRAM: s.LimitRAM, LimitCPU: s.LimitCPU, LogDays: s.LogDays,
	}, nil
}

func (e *Engine) host(sealed []byte, purpose string) string {
	if raw, err := e.box.Open(sealed, purpose); err == nil {
		return Host(string(raw))
	}
	return ""
}

// Beat is the last call to the heartbeat service. At is zero when there was none.
type Beat struct {
	At  int64  `json:"at"`
	Why string `json:"why"` // empty when it worked
}

// SetHeartbeat saves the address and calls it at once. An empty address turns it off.
func (e *Engine) SetHeartbeat(ctx context.Context, address string) (Beat, error) {
	address = strings.TrimSpace(address)
	if address != "" && !GoodAddress(address) {
		return Beat{}, &Wrong{"heartbeatUrl"}
	}
	err := e.store.ChangeSettings(ctx, func(s *store.Settings) error {
		if s.HeartbeatURL = nil; address != "" {
			s.HeartbeatURL = e.box.Seal([]byte(address), heartbeatPurpose)
		}
		return nil
	})
	if err != nil {
		return Beat{}, err
	}
	e.mu.Lock()
	e.beat = Beat{}
	e.mu.Unlock()
	b, err := e.beatOnce(ctx)
	if errors.Is(err, errNotWell) {
		return b, nil // it is saved, and is called as soon as MyVM is well
	}
	return b, err
}

var errNotWell = errors.New("MyVM itself is not well")

// beatOnce tells the heartbeat service that all is well. When MyVM cannot see problems
// anymore it stays silent, and then the service warns the admin.
func (e *Engine) beatOnce(ctx context.Context) (Beat, error) {
	if e.now().Sub(time.UnixMilli(e.checked.Load())) > beatEvery {
		return Beat{}, errNotWell
	}
	set, err := e.store.Settings(ctx)
	if err != nil || set.HeartbeatURL == nil {
		return Beat{}, err
	}
	address, err := e.box.Open(set.HeartbeatURL, heartbeatPurpose)
	if err != nil {
		return Beat{}, err
	}
	status, _, failure := e.request(ctx, http.MethodGet, string(address), nil)
	b := Beat{At: e.now().UnixMilli()}
	if failure != nil {
		b.Why = failure.Why
	} else if status >= 300 {
		b.Why = "refused"
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if b.Why != e.beat.Why {
		if b.Why != "" {
			e.log.Warn("the heartbeat service was not reached", "why", b.Why)
		} else {
			e.log.Info("the heartbeat service is reached again")
		}
	}
	e.beat = b
	return b, nil
}

func (e *Engine) heartbeat(ctx context.Context) {
	tick := time.NewTicker(beatEvery)
	defer tick.Stop()
	for {
		select {
		case <-tick.C:
			if _, err := e.beatOnce(ctx); err != nil && ctx.Err() == nil {
				e.log.Error("no heartbeat was sent", "error", err)
			}
		case <-ctx.Done():
			return
		}
	}
}
