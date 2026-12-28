package dockerproxy

import (
	"strings"
	"testing"
)

var id = strings.Repeat("a1", 32)

func TestParseAllowsOnlyTheListedRequests(t *testing.T) {
	allowed := []struct{ method, uri, upstream string }{
		{"GET", "/_ping", "/_ping"},
		{"GET", "/version", "/version"},
		{"GET", "/info", "/info"},
		{"GET", "/networks", "/networks"},
		{"GET", "/images/json", "/images/json"},
		{"GET", "/containers/json", "/containers/json"},
		{"GET", "/containers/json?all=1", "/containers/json?all=1"},
		{"GET", "/containers/" + id + "/json", "/containers/" + id + "/json"},
		{"GET", "/containers/" + id + "/logs?follow=1&stdout=1&stderr=1&tail=200&timestamps=1", "/containers/" + id + "/logs?follow=1&stderr=1&stdout=1&tail=200&timestamps=1"},
		{"GET", "/containers/" + id + "/logs?since=1766739600.123456789", "/containers/" + id + "/logs?since=1766739600.123456789"},
		{"GET", "/containers/" + id + "/stats?stream=0&one-shot=1", "/containers/" + id + "/stats?one-shot=1&stream=0"},
		{"POST", "/containers/" + id + "/start", "/containers/" + id + "/start"},
		{"POST", "/containers/" + id + "/stop?t=10", "/containers/" + id + "/stop?t=10"},
		{"POST", "/containers/" + id + "/restart", "/containers/" + id + "/restart"},
	}
	for _, c := range allowed {
		got, err := parse(c.method, c.uri)
		if err != nil {
			t.Errorf("%s %s: refused: %v", c.method, c.uri, err)
			continue
		}
		if got.upstream() != c.upstream {
			t.Errorf("%s %s: upstream = %q, want %q", c.method, c.uri, got.upstream(), c.upstream)
		}
	}
}

func TestParseRefusesEverythingElse(t *testing.T) {
	refused := []struct{ method, uri string }{
		// Ways to become root on the VM.
		{"POST", "/containers/create"},
		{"POST", "/containers/create?name=x"},
		{"POST", "/containers/" + id + "/exec"},
		{"POST", "/exec/" + id + "/start"},
		{"POST", "/build"},
		{"POST", "/images/create?fromImage=alpine"},
		{"POST", "/images/load"},
		{"POST", "/commit"},
		{"POST", "/plugins/pull"},
		{"POST", "/swarm/init"},
		{"POST", "/session"},
		{"POST", "/grpc"},
		{"GET", "/containers/" + id + "/archive?path=/"},
		{"PUT", "/containers/" + id + "/archive?path=/"},
		{"GET", "/containers/" + id + "/export"},
		{"POST", "/containers/" + id + "/attach?stdin=1&stream=1"},
		{"GET", "/containers/" + id + "/attach/ws?stdin=1"},
		// Loss of data or service.
		{"DELETE", "/containers/" + id},
		{"DELETE", "/containers/" + id + "?force=1"},
		{"DELETE", "/images/alpine"},
		{"DELETE", "/volumes/data"},
		{"DELETE", "/networks/shared"},
		{"POST", "/containers/prune"},
		{"POST", "/volumes/prune"},
		{"POST", "/containers/" + id + "/kill"},
		{"POST", "/containers/" + id + "/pause"},
		{"POST", "/containers/" + id + "/rename?name=x"},
		{"POST", "/containers/" + id + "/update"},
		// Reads that can carry secrets.
		{"GET", "/containers/" + id + "/top"},
		{"GET", "/containers/" + id + "/changes"},
		{"GET", "/volumes"},
		{"GET", "/secrets"},
		{"GET", "/configs"},
		{"GET", "/system/df"},
		{"GET", "/images/alpine/json"},
		{"GET", "/images/alpine/history"},
		// Wrong method for a listed path.
		{"POST", "/containers/json"},
		{"POST", "/containers/" + id + "/json"},
		{"GET", "/containers/" + id + "/stop"},
		{"HEAD", "/_ping"},
		{"DELETE", "/containers/" + id + "/stop"},
		{"get", "/_ping"},
		// Other spellings of a path.
		{"GET", "/v1.44/containers/json"},
		{"POST", "/v1.44/containers/create"},
		{"GET", "//containers/json"},
		{"GET", "/containers//json"},
		{"GET", "/containers/json/"},
		{"GET", "/containers/../containers/json"},
		{"POST", "/containers/" + id + "/stop/../exec"},
		{"POST", "/containers/" + id + "%2fexec"},
		{"POST", "/containers%2fcreate"},
		{"POST", "/containers/" + id + "/st%6fp"},
		{"GET", "/Containers/json"},
		{"GET", "/containers/json;x=1"},
		{"GET", "/containers/json#/exec"},
		{"GET", "/_ping\r\nX: y"},
		{"GET", "http://docker/containers/json"},
		{"GET", "*"},
		{"GET", ""},
		// A container is named only by its full id.
		{"POST", "/containers/web/stop"},
		{"POST", "/containers/" + id[:12] + "/stop"},
		{"POST", "/containers/" + strings.ToUpper(id) + "/stop"},
		{"POST", "/containers/" + id + "0/stop"},
		{"POST", "/containers/" + id + "\n/stop"},
		// Parameters.
		{"GET", "/containers/json?all=1&all=0"},
		{"GET", "/containers/json?all=yes"},
		{"GET", "/containers/json?size=1"},
		{"GET", "/containers/json?all=1;size=1"},
		{"GET", "/containers/json?all=%zz"},
		{"GET", "/containers/json?"},
		{"GET", "/containers/" + id + "/logs?tail=all"},
		{"GET", "/containers/" + id + "/logs?tail=99999999"},
		{"GET", "/containers/" + id + "/logs?tail=-1"},
		{"GET", "/containers/" + id + "/logs?details=1"},
		{"GET", "/containers/" + id + "/logs?since=1h"},
		{"GET", "/events?filters=%7B%7D"},
		{"POST", "/containers/" + id + "/stop?signal=SIGKILL"},
		{"POST", "/containers/" + id + "/stop?t=-1"},
		{"POST", "/containers/" + id + "/stop?t=999"},
		{"POST", "/containers/" + id + "/start?detachKeys=x"},
	}
	for _, c := range refused {
		if got, err := parse(c.method, c.uri); err == nil {
			t.Errorf("%s %q was allowed as %q", c.method, c.uri, got.upstream())
		}
	}
}

func TestEventsAreLimitedToContainerLifecycle(t *testing.T) {
	got, err := parse("GET", "/events?since=1766739600.5")
	if err != nil {
		t.Fatal(err)
	}
	up := got.upstream()
	if !strings.HasPrefix(up, "/events?filters=") || !strings.Contains(up, "since=1766739600.5") {
		t.Fatalf("upstream = %q", up)
	}
	if strings.Contains(up, "exec") {
		t.Fatalf("exec events carry command lines and must not be requested: %q", up)
	}
}
