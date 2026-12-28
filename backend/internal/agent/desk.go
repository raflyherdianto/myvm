package agent

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"net/http"
	"regexp"

	"myvm/internal/docker"
	"myvm/internal/dockerproxy"
	"myvm/internal/totp"
	"myvm/internal/wire"
)

// Desk answers what the hub asks for on behalf of an admin. It trusts nothing in the
// question: every action needs a grant that this VM gave out itself.
type Desk struct {
	Access  *Access
	Docker  *docker.Client
	Watcher *Watcher
	Relay   *Relay
	Changed func() // called after an action, so that the page sees the result soon
	Log     *slog.Logger
}

var containerID = regexp.MustCompile(`^[0-9a-f]{64}$`)

func (d *Desk) Answer(ctx context.Context, ask wire.Ask) wire.Answer {
	var a wire.Answer
	var err error
	switch ask.Do {
	case "new-key":
		var key []byte
		if key, err = d.Access.NewKey(ask.Token); err == nil {
			a.Secret = totp.Text(key)
		}
	case "confirm-key":
		if err = d.Access.ConfirmKey(ask.Token, ask.Code); err == nil {
			d.Changed()
		}
	case "unlock":
		grant, life, no := d.Access.Unlock(ask.Mode, ask.Code, ask.Grant)
		a.Grant, a.Seconds, err = grant, int(life.Seconds()), no
	case "lock":
		d.Access.Lock(ask.Grant)
	case "terminal":
		err = d.Relay.Open(ctx, ask.Relay, ask.Grant)
	default:
		if isAction(ask.Do) {
			err = d.act(ctx, ask)
			break
		}
		err = errors.New("the hub asked for something this agent does not know: update both")
	}
	if err == nil {
		return a
	}
	var denied *Denied
	var refused *docker.Error
	switch {
	case errors.As(err, &denied):
		return wire.Answer{Why: denied.Why, Left: denied.Left, Seconds: int(math.Ceil(denied.For.Seconds()))}
	case errors.Is(err, docker.ErrNotFound):
		return wire.Answer{Why: "gone"}
	case errors.As(err, &refused) && refused.Message == dockerproxy.ErrMode.Error():
		return wire.Answer{Why: "mode"}
	case errors.As(err, &refused) && refused.Code == http.StatusForbidden:
		return wire.Answer{Why: "protected"}
	case errors.As(err, &refused):
		return wire.Answer{Why: "docker", Detail: mask(refused.Message)}
	}
	d.Log.Error("could not do what was asked", "do", ask.Do, "error", err)
	return wire.Answer{Why: "failed"}
}

func isAction(do string) bool { return do == "start" || do == "stop" || do == "restart" }

func (d *Desk) act(ctx context.Context, ask wire.Ask) error {
	if err := d.Access.Check(ask.Grant, "control"); err != nil {
		d.Log.Warn("refused", "do", ask.Do, "container", ask.Container, "reason", err)
		return err
	}
	if !containerID.MatchString(ask.Container) {
		return docker.ErrNotFound
	}
	undo := func() {}
	if ask.Do != "start" {
		undo = d.Watcher.Asked(ask.Container)
	}
	d.Log.Info("action", "do", ask.Do, "container", ask.Container)
	err := d.Docker.Act(ctx, ask.Container, ask.Do)
	var refused *docker.Error
	if errors.Is(err, docker.ErrNotFound) || errors.As(err, &refused) {
		undo() // on any other error Docker may still be busy with it
	}
	d.Changed()
	return err
}
