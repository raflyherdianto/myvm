package agent

import (
	"strings"
	"testing"

	"myvm/internal/docker"
)

func TestMaskHidesSecretsAndKeepsTheRest(t *testing.T) {
	jwt := "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.dozjgNryP4J3jVmNHl0w5N_XgL0n3I9PlFUP0THsR8U"
	for in, want := range map[string]string{
		"password=hunter2 user=toko":                                   "password=[hidden] user=toko",
		`{"user":"toko","password":"hun\"ter2","id":4}`:                `{"user":"toko","password":"[hidden]","id":4}`,
		"DB_PASSWORD: hunter2":                                         "DB_PASSWORD: [hidden]",
		"MYSQL_ROOT_PASSWORD='two words' next":                         "MYSQL_ROOT_PASSWORD=[hidden] next",
		"connect postgres://toko:hunter2@db:5432/shop failed":          "connect postgres://toko:[hidden]@db:5432/shop failed",
		"redis://:hunter2@cache:6379":                                  "redis://:[hidden]@cache:6379",
		"Authorization: Bearer abc.def-123":                            "Authorization: [hidden]",
		"authorization=Basic dXNlcjpwYXNz ok":                          "authorization=[hidden] ok",
		"GET /reset?token=9f8e7d6c5b&lang=id 200":                      "GET /reset?token=[hidden]&lang=id 200",
		"api_key = sk_live_51Habcdefghijklmnop":                        "api_key = [hidden]",
		"using key sk_live_51Habcdefghijklmnop now":                    "using key [hidden] now",
		"aws AKIAIOSFODNN7EXAMPLE used":                                "aws [hidden] used",
		"push with ghp_abcdefghijklmnopqrstuvwxyz0123456789":           "push with [hidden]",
		"session " + jwt + " expired":                                  "session [hidden] expired",
		"POST /bot123456789:" + "AAHdqTcvCH1vGWJxfSeofSAs0K5PALDsaw/x": "POST /bot[hidden]/x",
		"-----BEGIN RSA PRIVATE KEY-----":                              "[hidden]",
		"client_secret=abc123;scope=all":                               "client_secret=[hidden];scope=all",

		"GET /produk?limit=100 200 74ms":                 "GET /produk?limit=100 200 74ms",
		"password changed for user 4":                    "password changed for user 4",
		"wrong password":                                 "wrong password",
		"token expired":                                  "token expired",
		"http://example.com:8080/a@b":                    "http://example.com:8080/a@b",
		"commit 3f786850e387550fdab836ed7e6dc881de23001": "commit 3f786850e387550fdab836ed7e6dc881de23001",
		"password=":                                      "password=",
		"":                                               "",
	} {
		if got := mask(in); got != want {
			t.Errorf("mask(%q)\n got %q\nwant %q", in, got, want)
		}
	}
}

func TestMaskHidesAWholePrivateKey(t *testing.T) {
	body := strings.Repeat("Ab1/", 16)
	var in []docker.Line
	for _, text := range []string{body, "start", "-----BEGIN OPENSSH PRIVATE KEY-----", body, "c2hvcnQ=", "-----END OPENSSH PRIVATE KEY-----", "listening on 8080"} {
		in = append(in, docker.Line{Text: text})
	}
	var got []string
	for _, l := range (&masker{}).lines(in) {
		got = append(got, l.Text)
	}
	if want := "[hidden]|start|[hidden]|[hidden]|[hidden]|-----END OPENSSH PRIVATE KEY-----|listening on 8080"; strings.Join(got, "|") != want {
		t.Errorf("got %q", got)
	}
	if open := (&masker{off: true}).lines(in); open[3].Text != body {
		t.Error("masking cannot be turned off")
	}
}

func TestMaskIsFastOnLongLines(t *testing.T) {
	for _, s := range []string{strings.Repeat("a", 4096), strings.Repeat("password", 512), strings.Repeat("://a:", 800), strings.Repeat(`"token":"\`, 400)} {
		mask(s)
	}
}

func TestLevelReadsCommonFormats(t *testing.T) {
	for in, want := range map[string]string{
		"FATAL ERROR: Reached heap limit":            "error",
		"2026-12-26 ERROR could not connect":         "error",
		`{"level":"error","msg":"x"}`:                "error",
		"panic: runtime error: index out of range":   "error",
		"java.lang.NullPointerException: x":          "error",
		"Traceback (most recent call last):":         "error",
		"[warn] slow query":                          "warn",
		"WRN Connection terminated":                  "warn",
		"level=warning msg=x":                        "warn",
		"DeprecationWarning: x":                      "warn",
		"GET / 200 18ms":                             "info",
		"build finished with 0 errors, 0 warnings":   "info",
		"no errors found":                            "info",
		"LOG:  checkpoint complete":                  "info",
		`127.0.0.1 - "GET /errors.css HTTP/1.1" 200`: "info",
		`{"level":"info","error":null}`:              "info",
		"terror and mirrored":                        "info",
	} {
		if got := level(in); got != want {
			t.Errorf("level(%q) = %s, want %s", in, got, want)
		}
	}
}
