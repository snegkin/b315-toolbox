package main

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
)

func TestAuth(t *testing.T) {
	answer := ""
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			io.WriteString(w, "<response><SesInfo>SessionID=a</SesInfo><TokInfo>t</TokInfo></response>")
			return
		}
		io.WriteString(w, answer)
	}))
	defer s.Close()
	d := t.TempDir()
	u, p, ss, ho := hlURL, hlPass, hlSess, hlHost
	hlURL, hlPass, hlSess, hlHost = s.URL, filepath.Join(d, "p"), filepath.Join(d, "s"), ""
	defer func() { hlURL, hlPass, hlSess, hlHost = u, p, ss, ho }()
	e := func(c string) string { return "<error><code>" + c + "</code></error>" }
	for _, c := range []struct{ answer, want string }{
		{e("108006"), "bad"}, {e("108007"), "busy"}, {e("108003"), "busy"}, {"<response>OK</response>", "ok"},
	} {
		answer = c.answer
		if r := auth("secret"); r[c.want] == nil {
			t.Errorf("%s: %v", c.answer, r)
		}
		if _, err := os.Stat(hlPass); (err == nil) != (c.want == "ok") {
			t.Errorf("%s: пароль сохранён: %v", c.answer, err == nil)
		}
	}
	answer = e("108006")
	auth("wrong")
	if b, _ := os.ReadFile(hlPass); string(b) != "secret" {
		t.Error("неверный пароль затёр сохранённый")
	}
	s.Close()
	if auth("secret")["busy"] == nil {
		t.Error("нет связи — не повод считать пароль неверным")
	}
}

func TestDead(t *testing.T) {
	for i, c := range []struct {
		d    map[string]int
		n    int
		want bool
	}{{nil, 0, false}, {nil, 2, false}, {map[string]int{"a": -1}, 2, false}, {map[string]int{"a": -1, "b": -1}, 2, true}, {map[string]int{"a": -1, "b": 90}, 2, false}} {
		if dead(c.d, c.n) != c.want {
			t.Error(i)
		}
	}
}

func TestOwnHeaders(t *testing.T) {
	f := url.Values{"own": {"1"}, "h_os": {" Android "}, "h_hwid": {""}}
	if h, err := ownHeaders(f, map[string]string{"hwid": "x", "ua": "y"}); err != nil || len(h) != 2 || h["os"] != "Android" || h["hwid"] != "x" {
		t.Error(h, err)
	}
	f.Set("h_ua", "Привет")
	if _, err := ownHeaders(f, nil); err != errHeader {
		t.Error(err)
	}
	if h, _ := ownHeaders(url.Values{"h_os": {"A"}}, nil); len(h) != 0 {
		t.Error(h)
	}
}

func TestDownloadWhy(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(403) }))
	defer s.Close()
	if vpnUp() {
		t.Skip("порт VPN занят")
	}
	_, err := download(&Conf{}, Source{URL: s.URL})
	if !errors.Is(err, errNoVPN) || why(err) != "сайт ответил ошибкой 403" {
		t.Error(err, why(err))
	}
}

func TestLastCheck(t *testing.T) {
	b := []byte(`{"time":1000,"d":{"a":5,"b":-1}}`)
	if d, ago := lastCheck(b, 1185); ago != 3 || d["a"] != 5 || d["b"] != -1 {
		t.Error(d, ago)
	}
	if d, ago := lastCheck(b, 10); ago != -1 || len(d) != 0 {
		t.Error("часы назад", d, ago)
	}
	if _, ago := lastCheck([]byte("x"), 10); ago != -1 {
		t.Error(ago)
	}
}
