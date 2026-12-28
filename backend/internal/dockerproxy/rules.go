// Package dockerproxy is the only part of MyVM that can reach the Docker socket.
//
// Access to that socket equals root on the VM, so the proxy refuses everything it does not
// know. It never forwards the caller's request: it recognises one of a few requests, then
// builds a new one for Docker from the checked parts.
package dockerproxy

import (
	"errors"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

type endpoint string

const (
	ping       endpoint = "ping"
	version    endpoint = "version"
	info       endpoint = "info"
	networks   endpoint = "networks"
	images     endpoint = "images"
	containers endpoint = "containers"
	events     endpoint = "events"
	inspect    endpoint = "inspect"
	logs       endpoint = "logs"
	stats      endpoint = "stats"
	start      endpoint = "start"
	stop       endpoint = "stop"
	restart    endpoint = "restart"
)

type rule struct {
	method string
	params map[string]func(string) bool
}

var rules = map[endpoint]rule{
	ping:       {method: "GET"},
	version:    {method: "GET"},
	info:       {method: "GET"},
	networks:   {method: "GET"},
	images:     {method: "GET"},
	containers: {method: "GET", params: check{"all": isBool}},
	events:     {method: "GET", params: check{"since": isTime, "until": isTime}},
	inspect:    {method: "GET"},
	logs: {method: "GET", params: check{
		"follow": isBool, "stdout": isBool, "stderr": isBool, "timestamps": isBool,
		"tail": upTo(10000), "since": isTime, "until": isTime,
	}},
	stats:   {method: "GET", params: check{"stream": isBool, "one-shot": isBool}},
	start:   {method: "POST"},
	stop:    {method: "POST", params: check{"t": upTo(120)}},
	restart: {method: "POST", params: check{"t": upTo(120)}},
}

type check = map[string]func(string) bool

var fixedPaths = map[string]endpoint{
	"/_ping":           ping,
	"/version":         version,
	"/info":            info,
	"/networks":        networks,
	"/images/json":     images,
	"/containers/json": containers,
	"/events":          events,
}

// Only a full container id is accepted. Names and short ids can be moved to another
// container between the protection check and the action.
var containerPath = regexp.MustCompile(`\A/containers/([0-9a-f]{64})/([a-z]+)\z`)

var containerPaths = map[string]endpoint{
	"json": inspect, "logs": logs, "stats": stats,
	"start": start, "stop": stop, "restart": restart,
}

// lifecycle lists the events MyVM needs. Exec events are left out: they carry whole command
// lines, and health checks produce them all the time.
const lifecycle = `{"event":["create","start","die","oom","kill","stop","destroy","rename","pause","unpause"],"type":["container"]}`

var errRefused = errors.New("not in the list of allowed Docker requests")

type request struct {
	endpoint endpoint
	id       string
	query    url.Values
}

// parse recognises an allowed request from the raw method and request target. The target is
// compared as sent, without decoding, so other spellings of a path do not match.
func parse(method, target string) (request, error) {
	path, rawQuery, hasQuery := strings.Cut(target, "?")
	req := request{endpoint: fixedPaths[path]}
	if req.endpoint == "" {
		m := containerPath.FindStringSubmatch(path)
		if m == nil {
			return request{}, errRefused
		}
		req.id, req.endpoint = m[1], containerPaths[m[2]]
	}
	r, ok := rules[req.endpoint]
	if !ok || r.method != method || (hasQuery && rawQuery == "") {
		return request{}, errRefused
	}
	q, err := url.ParseQuery(rawQuery)
	if err != nil {
		return request{}, errRefused
	}
	for name, values := range q {
		valid := r.params[name]
		if valid == nil || len(values) != 1 || !valid(values[0]) {
			return request{}, errRefused
		}
	}
	req.query = q
	return req, nil
}

// upstream is the request target for Docker, without the API version.
func (r request) upstream() string {
	var path string
	for p, e := range fixedPaths {
		if e == r.endpoint {
			path = p
		}
	}
	for p, e := range containerPaths {
		if e == r.endpoint {
			path = "/containers/" + r.id + "/" + p
		}
	}
	q := url.Values{}
	for k, v := range r.query {
		q[k] = v
	}
	if r.endpoint == events {
		q.Set("filters", lifecycle)
	}
	if len(q) == 0 {
		return path
	}
	return path + "?" + q.Encode()
}

func isBool(s string) bool { return s == "0" || s == "1" }

var unixTime = regexp.MustCompile(`\A[0-9]{1,10}(\.[0-9]{1,9})?\z`)

func isTime(s string) bool { return unixTime.MatchString(s) }

func upTo(limit int) func(string) bool {
	return func(s string) bool {
		n, err := strconv.Atoi(s)
		return err == nil && n >= 0 && n <= limit && strconv.Itoa(n) == s
	}
}
