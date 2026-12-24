package main

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestUpgrade(t *testing.T) {
	pub, key, _ := ed25519.GenerateKey(nil)
	_, alien, _ := ed25519.GenerateKey(nil)
	oldPub, oldURL, oldVer, oldVia := updPub, updURL, verFile, updVia
	defer func() { updPub, updURL, verFile, updVia = oldPub, oldURL, oldVer, oldVia }()
	updPub, updVia = base64.StdEncoding.EncodeToString(pub), func() bool { return false }
	verFile = t.TempDir() + "/version"
	os.WriteFile(verFile, []byte("1.4.9\n"), 0600)
	file := []byte("архив")
	sum := sha256.Sum256(file)
	good := release{V: "1.4.10", Min: "1.4.4", Sum: hex.EncodeToString(sum[:]), Size: int64(len(file)), Notes: "x"}
	for _, c := range []struct {
		name string
		edit func(r *release)
		key  ed25519.PrivateKey
		body string
		want string
	}{
		{"новая", nil, key, "архив", ""},
		{"чужая подпись", nil, alien, "архив", "Подпись"},
		{"та же версия", func(r *release) { r.V = "1.4.9" }, key, "архив", "Уже"},
		{"старая", func(r *release) { r.V = "1.3.99" }, key, "архив", "Уже"},
		{"нужен установщик", func(r *release) { r.Min = "1.4.10" }, key, "архив", "установщик"},
		{"подменён файл", nil, key, "АРХИВ", "повреждён"},
		{"файл больше", nil, key, "архивархив", "GitHub"},
		{"путь в версии", func(r *release) { r.V = "../1" }, key, "архив", "повреждено"},
		{"нет файла", nil, key, "", "GitHub"},
	} {
		r := good
		if c.edit != nil {
			c.edit(&r)
		}
		j, _ := json.Marshal(r)
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
			switch q.URL.Path {
			case "/latest/download/update.json":
				w.Write(j)
			case "/latest/download/update.sig":
				w.Write([]byte(base64.StdEncoding.EncodeToString(ed25519.Sign(c.key, j)) + "\n"))
			case "/download/v" + r.V + "/b315-router.tgz":
				if c.body == "" {
					w.WriteHeader(404)
				}
				w.Write([]byte(c.body))
			default:
				w.WriteHeader(404)
			}
		}))
		updURL = s.URL
		p := t.TempDir() + "/f"
		v, err := upGet(p)
		s.Close()
		if c.want == "" {
			if b, _ := os.ReadFile(p); err != nil || v != "1.4.10" || string(b) != "архив" {
				t.Errorf("%s: %v %v", c.name, v, err)
			}
		} else if _, e := os.Stat(p); err == nil || !strings.Contains(err.Error(), c.want) || e == nil {
			t.Errorf("%s: %v, файл %v", c.name, err, e == nil)
		}
	}
	if b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(oldPub)); err != nil || len(b) != 32 {
		t.Error("update.pub повреждён")
	}
}
