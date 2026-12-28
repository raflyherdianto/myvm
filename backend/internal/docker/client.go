package docker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// ErrNotFound means the container does not exist any more.
var ErrNotFound = errors.New("container not found")

// Client talks to Docker through the MyVM proxy.
type Client struct{ http *http.Client }

func NewClient(rt http.RoundTripper) *Client {
	return &Client{http: &http.Client{Transport: rt}}
}

func (c *Client) List(ctx context.Context) ([]ListItem, error) {
	return get[[]ListItem](ctx, c, "/containers/json?all=1")
}

func (c *Client) Inspect(ctx context.Context, id string) (Container, error) {
	return get[Container](ctx, c, "/containers/"+id+"/json")
}

func (c *Client) Info(ctx context.Context) (Info, error) { return get[Info](ctx, c, "/info") }

func (c *Client) Networks(ctx context.Context) ([]Network, error) {
	return get[[]Network](ctx, c, "/networks")
}

func (c *Client) Images(ctx context.Context) ([]Image, error) {
	return get[[]Image](ctx, c, "/images/json")
}

// Stats takes one reading. CPU use follows from comparing two of them.
func (c *Client) Stats(ctx context.Context, id string) (Stats, error) {
	return get[Stats](ctx, c, "/containers/"+id+"/stats?one-shot=1&stream=0")
}

// Events calls emit for every container event after since, until ctx ends or the stream
// breaks. It calls ready once Docker has accepted the subscription.
func (c *Client) Events(ctx context.Context, since time.Time, ready func(), emit func(Event)) error {
	target := "/events"
	if !since.IsZero() {
		target += "?since=" + stamp(since)
	}
	body, err := c.open(ctx, target)
	if err != nil {
		return err
	}
	defer body.Close()
	ready()
	dec := json.NewDecoder(body)
	for {
		var e Event
		if err := dec.Decode(&e); err != nil {
			return err
		}
		emit(e)
	}
}

type LogOptions struct {
	Follow bool
	Tail   int
	Since  time.Time
}

// Logs calls emit for each line. With Follow it returns when the container stops.
func (c *Client) Logs(ctx context.Context, id string, o LogOptions, emit func(Line)) error {
	q := url.Values{"stdout": {"1"}, "stderr": {"1"}, "timestamps": {"1"}, "tail": {strconv.Itoa(o.Tail)}}
	if o.Follow {
		q.Set("follow", "1")
	}
	if !o.Since.IsZero() {
		q.Set("since", stamp(o.Since))
	}
	body, err := c.open(ctx, "/containers/"+id+"/logs?"+q.Encode())
	if err != nil {
		return err
	}
	defer body.Close()
	return ReadLogs(body, emit)
}

// Act starts, stops or restarts a container and waits until Docker is done. Nothing happens
// when it is already in that state.
func (c *Client) Act(ctx context.Context, id, action string) error {
	body, err := c.do(ctx, http.MethodPost, "/containers/"+url.PathEscape(id)+"/"+url.PathEscape(action))
	if err != nil {
		return err
	}
	return body.Close()
}

func (c *Client) open(ctx context.Context, target string) (io.ReadCloser, error) {
	return c.do(ctx, http.MethodGet, target)
}

// Error is an answer of Docker, or of the proxy in front of it, that is not a success.
type Error struct {
	Code    int
	Message string
}

func (e *Error) Error() string { return fmt.Sprintf("docker answered %d: %s", e.Code, e.Message) }

func (c *Client) do(ctx context.Context, method, target string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, method, "http://docker"+target, nil)
	if err != nil {
		return nil, err
	}
	res, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	switch res.StatusCode {
	case http.StatusOK, http.StatusNoContent, http.StatusNotModified:
		return res.Body, nil
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotFound {
		return nil, ErrNotFound
	}
	var body struct{ Message string }
	_ = json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&body)
	return nil, &Error{res.StatusCode, body.Message}
}

func get[T any](ctx context.Context, c *Client, target string) (T, error) {
	var v T
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	body, err := c.open(ctx, target)
	if err != nil {
		return v, err
	}
	defer body.Close()
	return v, json.NewDecoder(body).Decode(&v)
}

func stamp(t time.Time) string {
	return fmt.Sprintf("%d.%09d", t.Unix(), t.Nanosecond())
}
