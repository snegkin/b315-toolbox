package main

import (
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestPing(t *testing.T) {
	to := ""
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if to != "" {
			w.Header().Set("Location", to)
			w.WriteHeader(302)
		}
	}))
	defer s.Close()
	portalURL = s.URL
	for loc, want := range map[string]string{"": "", "/x": "", "https://ya.ru/": "", "http://dostup.example.ru/a?b=1": "http://dostup.example.ru/", "javascript:1": ""} {
		to = loc
		if g := portal(); g != want {
			t.Errorf("%q: %q", loc, g)
		}
	}
	if ms, err := probe(s.URL, false, time.Second); err != nil || ms < 1 {
		t.Error(ms, err)
	}
	// соединение открылось, но данные не идут: сайт недоступен
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	defer l.Close()
	if _, err := probe("https://"+l.Addr().String(), false, 300*time.Millisecond); err == nil || why(err) != "не отвечает" {
		t.Error("молчащий сервер принят за рабочий", err)
	}
	x := httptest.NewTLSServer(nil)
	defer x.Close()
	if _, err := probe(x.URL, false, time.Second); err == nil || why(err) != "чужой сертификат" {
		t.Error("чужой сертификат", err)
	}
	for h, ok := range map[string]bool{"ya.ru": true, "a-b.example.com": true, "xn--p1ai.xn--p1ai": true, "localhost": false, "192.168.8.1": false, "a b.ru": false, "a.ru/x": false, "": false} {
		if hostRe.MatchString(h) != ok {
			t.Error(h)
		}
	}
}
