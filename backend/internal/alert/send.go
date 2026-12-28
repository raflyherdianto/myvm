package alert

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"myvm/internal/buildinfo"
	"myvm/internal/store"
)

const (
	Telegram = "Telegram"
	Webhook  = "Webhook"

	tokenPurpose     = "telegram token"
	webhookPurpose   = "webhook address"
	heartbeatPurpose = "heartbeat address"

	atOnce    = 10 // alerts in one message
	giveUp    = 6 * time.Hour
	maxRetry  = 10 * time.Minute
	beatEvery = time.Minute
)

// Failure is why a message did not arrive. Why is one of token, chat, blocked, busy,
// address, refused and unreachable.
type Failure struct {
	Why   string
	Final bool // trying again will not help
	After time.Duration
}

func (f *Failure) Error() string { return f.Why }

func channels(s store.Settings) []string {
	out := []string{}
	if s.TelegramOn {
		out = append(out, Telegram)
	}
	if s.WebhookOn {
		out = append(out, Webhook)
	}
	return out
}

// deliver sends waiting messages, right after they were made or when it is time to retry.
func (e *Engine) deliver(ctx context.Context) {
	for {
		if err := e.send(ctx); err != nil && ctx.Err() == nil {
			e.log.Error("could not work on waiting messages", "error", err)
		}
		select {
		case <-e.wake:
			select {
			case <-time.After(gather + 100*time.Millisecond):
			case <-ctx.Done():
				return
			}
		case <-time.After(15 * time.Second):
		case <-ctx.Done():
			return
		}
	}
}

func (e *Engine) send(ctx context.Context) error {
	set, err := e.store.Settings(ctx)
	if err != nil {
		return err
	}
	on := channels(set)
	if err := e.store.DropNotices(ctx, on); err != nil {
		return err
	}
	for _, channel := range on {
		for {
			more, err := e.sendSome(ctx, set, channel)
			if err != nil {
				return err
			}
			if !more {
				break
			}
		}
	}
	return nil
}

// sendSome sends one message. It returns true when there may be more to send.
func (e *Engine) sendSome(ctx context.Context, set store.Settings, channel string) (bool, error) {
	const most = 200
	now := e.now()
	due, err := e.store.DueNotices(ctx, channel, now, most)
	if err != nil || len(due) == 0 {
		return false, err
	}
	ids, tries, oldest := make([]int64, len(due)), 0, now
	for i, n := range due {
		ids[i], tries = n.ID, max(tries, n.Tries)
		if n.CreatedAt.Before(oldest) {
			oldest = n.CreatedAt
		}
	}
	failure := e.post(ctx, set, channel, e.compose(set.Lang, due, now), due)
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	if failure == nil {
		if err := e.store.FinishNotices(ctx, ids, channel, true); err != nil {
			return false, err
		}
		e.changed()
		return len(due) == most, nil
	}
	if failure.Final || now.Sub(oldest) > giveUp {
		e.log.Error("a message was not sent", "channel", channel, "why", failure.Why)
		if err := e.store.FinishNotices(ctx, ids, channel, false); err != nil {
			return false, err
		}
		e.changed()
		return false, nil
	}
	wait := max(min(5*time.Second<<min(tries, 10), maxRetry), failure.After)
	e.log.Warn("a message has to wait", "channel", channel, "why", failure.Why, "retry", wait)
	return false, e.store.PostponeNotices(ctx, ids, now.Add(wait))
}

func (e *Engine) compose(lang string, due []store.Notice, now time.Time) string {
	l := languages[lang]
	var b strings.Builder
	for i, n := range due {
		if i == atOnce {
			fmt.Fprintf(&b, "\n\n"+l.more+"\n%s/alerts", len(due)-i, e.origin)
			break
		}
		if i > 0 {
			b.WriteString("\n\n")
		}
		b.WriteString(l.sentence(n, now) + "\n" + e.link(n.Alert))
	}
	return b.String()
}

func (e *Engine) post(ctx context.Context, set store.Settings, channel, text string, about []store.Notice) *Failure {
	if channel == Telegram {
		token, err := e.box.Open(set.TelegramToken, tokenPurpose)
		if err != nil {
			return &Failure{Why: "token", Final: true}
		}
		return e.toTelegram(ctx, string(token), "sendMessage", map[string]any{
			"chat_id": set.TelegramChat, "text": text, "link_preview_options": map[string]any{"is_disabled": true},
		}, nil)
	}
	address, err := e.box.Open(set.WebhookURL, webhookPurpose)
	if err != nil {
		return &Failure{Why: "address", Final: true}
	}
	events := make([]map[string]any, 0, len(about))
	for _, n := range about {
		a := n.Alert
		state, container := "open", ""
		if n.Over {
			state = "over"
		}
		if a.Kind == Stopped {
			container = a.Subject
		}
		events = append(events, map[string]any{
			"kind": a.Kind, "state": state, "vm": a.VM, "container": container, "reason": a.Reason, "value": a.Value, "at": a.At.UTC(), "url": e.link(a),
		})
	}
	// Slack and Mattermost show "text", Discord shows "content".
	status, _, failure := e.request(ctx, http.MethodPost, string(address), map[string]any{"text": text, "content": text, "alerts": events})
	switch {
	case failure != nil:
		return failure
	case status == http.StatusTooManyRequests || status >= 500:
		return &Failure{Why: "busy"}
	case status >= 300:
		return &Failure{Why: "refused", Final: true}
	}
	return nil
}

// toTelegram calls the Bot API. The address contains the token, so it is never logged.
func (e *Engine) toTelegram(ctx context.Context, token, method string, body, result any) *Failure {
	status, answer, failure := e.request(ctx, http.MethodPost, e.telegram+"/bot"+token+"/"+method, body)
	if failure != nil {
		return failure
	}
	var reply struct {
		OK          bool            `json:"ok"`
		Result      json.RawMessage `json:"result"`
		Description string          `json:"description"`
		Parameters  struct {
			RetryAfter int `json:"retry_after"`
		} `json:"parameters"`
	}
	bad := json.Unmarshal(answer, &reply) != nil
	switch {
	case status == http.StatusOK && !bad && reply.OK:
		if result != nil && json.Unmarshal(reply.Result, result) != nil {
			return &Failure{Why: "unreachable"}
		}
		return nil
	case status == http.StatusUnauthorized || status == http.StatusNotFound:
		return &Failure{Why: "token", Final: true}
	case status == http.StatusForbidden:
		return &Failure{Why: "blocked", Final: true}
	case status == http.StatusBadRequest && strings.Contains(reply.Description, "chat"):
		return &Failure{Why: "chat", Final: true}
	case status == http.StatusTooManyRequests || status >= 500 || bad:
		return &Failure{Why: "busy", After: time.Duration(min(max(reply.Parameters.RetryAfter, 0), 3600)) * time.Second}
	}
	return &Failure{Why: "refused", Final: true}
}

func (e *Engine) request(ctx context.Context, method, address string, body any) (int, []byte, *Failure) {
	var content io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return 0, nil, &Failure{Why: "refused", Final: true}
		}
		content = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, address, content)
	if err != nil {
		return 0, nil, &Failure{Why: "address", Final: true}
	}
	req.Header.Set("User-Agent", "MyVM/"+buildinfo.Version)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := e.web.Do(req)
	if errors.Is(err, errInternal) {
		return 0, nil, &Failure{Why: "address", Final: true}
	} else if err != nil {
		return 0, nil, &Failure{Why: "unreachable"}
	}
	defer res.Body.Close()
	answer, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return 0, nil, &Failure{Why: "unreachable"}
	}
	return res.StatusCode, answer, nil
}
