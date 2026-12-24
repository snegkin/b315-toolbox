package main

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPartGet(t *testing.T) {
	body := make([]byte, 300<<10)
	rand.New(rand.NewSource(1)).Read(body)
	var gz bytes.Buffer
	z := gzip.NewWriter(&gz)
	z.Write(body)
	z.Close()
	h := func(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }
	oldT, oldU, oldV, oldP := partsTxt, updURL, updVia, partPause
	defer func() { partsTxt, updURL, updVia, partPause = oldT, oldU, oldV, oldP }()
	updVia, partPause = func() bool { return false }, time.Millisecond
	set := func(sum string, full int) {
		partsTxt = fmt.Sprintf("9.9.9\nxray xray.gz %s %d %d\nagh agh.tgz %s %d 1\n", sum, gz.Len(), full, h(body), len(body))
	}
	for _, c := range []struct {
		name, part string
		cut        int // отдавать не больше стольких байт за раз
		rng        bool
		sum        string
		full       int
		want       string
	}{
		{"целиком", "xray", 0, true, "", 300, ""},
		{"обрывы с продолжением", "xray", 70000, true, "", 300, ""},
		{"обрывы, архив", "agh", 70000, true, "", 300, ""},
		{"сервер не умеет продолжать", "xray", -70000, false, "", 300, ""},
		{"чужой файл", "xray", 0, true, h([]byte("x")), 300, "повреждён"},
		{"больше обещанного", "xray", 0, true, "", 100, "повреждён"},
		{"нет такой", "zzz", 0, true, "", 300, "Неизвестная"},
	} {
		n := 0
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			n++
			b := body
			if r.URL.Path == "/download/v9.9.9/xray.gz" {
				b = gz.Bytes()
			} else if r.URL.Path != "/download/v9.9.9/agh.tgz" {
				w.WriteHeader(404)
				return
			}
			at := 0
			fmt.Sscanf(r.Header.Get("Range"), "bytes=%d-", &at)
			cut := c.cut
			if !c.rng {
				at, cut = 0, -c.cut*n // каждый раз отдаёт чуть больше
			}
			w.Header().Set("Content-Length", fmt.Sprint(len(b)-at))
			if at > 0 {
				w.WriteHeader(206)
			}
			b = b[at:]
			if cut > 0 && len(b) > cut {
				b = b[:cut]
			}
			w.Write(b)
		}))
		updURL = srv.URL
		sum := c.sum
		if sum == "" {
			sum = h(gz.Bytes())
		}
		set(sum, c.full)
		p, last := filepath.Join(t.TempDir(), "f"), 0
		got, err := partGet(c.part, p, func(k int) { last = k })
		srv.Close()
		if c.want != "" {
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("%s: %v", c.name, err)
			}
			if _, e := os.Stat(p); e == nil {
				t.Errorf("%s: файл остался", c.name)
			}
			continue
		}
		b, _ := os.ReadFile(p)
		if err != nil || got != h(body) || !bytes.Equal(b, body) || last != 100 {
			t.Errorf("%s: %v %s %d%%", c.name, err, got, last)
		}
	}
	updURL = "http://127.0.0.1:1"
	if _, err := partGet("xray", filepath.Join(t.TempDir(), "f"), func(int) {}); err != errNet {
		t.Errorf("нет сети: %v", err)
	}
}

func TestPartsList(t *testing.T) {
	tag, l := partList()
	if !verRe.MatchString(tag) || len(l) != 5 {
		t.Fatal(tag, l)
	}
	for _, p := range l {
		if len(p.sum) != 64 || p.size <= 0 || p.full<<10 < p.size {
			t.Error(p)
		}
	}
}
