package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

// заводская программа отвечает данными только при своём адресе в Host
func TestHilinkHost(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Host != "192.168.8.1":
			http.Redirect(w, r, "/html/index.html", http.StatusTemporaryRedirect)
		case r.URL.Path == "/api/webserver/SesTokInfo":
			io.WriteString(w, "<response><SesInfo>SessionID=a</SesInfo><TokInfo>t</TokInfo></response>")
		default:
			io.WriteString(w, "<response>OK</response>")
		}
	}))
	defer s.Close()
	hlURL, hlSess = s.URL, filepath.Join(t.TempDir(), "s")
	var h hilink
	hlHost = "192.168.8.1"
	if err := h.login("x"); err != nil {
		t.Error(err)
	}
	hlHost = ""
	if err := h.login("x"); err == nil {
		t.Error("перенаправление принято за ответ")
	}
}
