package main

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
)

// socks — простейший SOCKS5: любой адрес ведёт на to, запрошенные имена складываются в names
func socks(t *testing.T, to string, names chan string) {
	l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", socksPort))
	if err != nil {
		t.Skip("порт занят: ", err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				b := make([]byte, 300)
				if _, err := io.ReadFull(c, b[:3]); err != nil {
					return // проверка, что порт открыт
				}
				c.Write([]byte{5, 0})
				io.ReadFull(c, b[:5])
				n := int(b[4])
				io.ReadFull(c, b[:n+2])
				names <- string(b[:n])
				c.Write([]byte{5, 0, 0, 1, 0, 0, 0, 0, 0, 0})
				r, err := net.Dial("tcp", to)
				if err != nil {
					return
				}
				defer r.Close()
				go io.Copy(r, c)
				io.Copy(c, r)
			}()
		}
	}()
}

func TestVia(t *testing.T) {
	old := dir
	dir = t.TempDir()
	defer func() { dir = old }()
	hits := 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		fmt.Fprint(w, "trojan://demo@a.example.com:443#A")
	}))
	defer s.Close()
	c := load()
	c.Sources = []Source{{ID: "a1", URL: s.URL, Via: true}}
	c.save()

	// VPN нет: напрямую не идём
	update()
	if g := load().Sources[0]; g.Status != "novpn" || hits != 0 {
		t.Fatalf("без VPN: %q, прямых запросов %d", g.Status, hits)
	}
	// имя, которое напрямую не открыть: дойдёт только через прокси
	names := make(chan string, 9)
	socks(t, strings.TrimPrefix(s.URL, "http://"), names)
	c.Sources[0].URL = "http://sub.invalid/x"
	c.save()
	update()
	if g := load().Sources[0]; g.Status != "ok" || g.Count != 1 || !g.Via || hits != 1 || <-names != "sub.invalid" {
		t.Fatalf("через VPN: %+v, запросов %d", g, hits)
	}
	// без галочки: напрямую, прокси не нужен
	c = load()
	if again, err := c.edit(url.Values{"id": {"a1"}, "via": {"0"}}); err != nil || !again {
		t.Fatal(again, err)
	}
	c.save()
	if c.Sources[0].Via {
		t.Fatal("галочка не снялась")
	}
	c.Sources[0].URL = s.URL
	c.save()
	update()
	if load().Sources[0].Status != "ok" || hits != 2 || len(names) != 0 {
		t.Fatal("напрямую не скачалось")
	}
	if _, err := os.Stat(dir + "/cache/a1"); err != nil {
		t.Fatal(err)
	}
}

func TestEdit(t *testing.T) {
	old := dir
	dir = t.TempDir()
	defer func() { dir = old }()
	got := http.Header{}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header
		fmt.Fprint(w, "trojan://demo@a.example.com:443#A")
	}))
	defer s.Close()
	c := load()
	c.On = true
	c.Headers = map[string]string{"hwid": "common", "model": "M"}
	c.Sources = []Source{{ID: "a1", URL: s.URL}}
	v := func(kv ...string) url.Values {
		f := url.Values{"id": {"a1"}}
		for i := 0; i < len(kv); i += 2 {
			f.Set(kv[i], kv[i+1])
		}
		return f
	}
	ok := func(want bool, f url.Values) {
		t.Helper()
		if again, err := c.edit(f); err != nil || again != want {
			t.Fatal(f, again, err)
		}
		c.save()
	}
	ok(false, v("name", " Дача\n")) // одно название: скачивать незачем
	ok(true, v("name", "Дача", "own", "1", "h_hwid", "mine"))
	update()
	if g := load().Sources[0]; got.Get("X-HWID") != "mine" || got.Get("X-Device-model") != "M" || g.Status != "ok" || g.Name != "Дача" {
		t.Fatal(got, g)
	}
	c = load()
	ok(false, v("own", "1")) // пустой HWID не стирает прежний
	if c.Sources[0].Headers["hwid"] != "mine" || mask(c.Sources[0])["headers"].(M)["hwid"] != true {
		t.Fatal("HWID потерян или показан")
	}
	ok(true, v("own", "0"))
	update()
	if got.Get("X-HWID") != "common" {
		t.Fatal(got)
	}
	bad := func(f url.Values) {
		t.Helper()
		c := load()
		if _, err := c.edit(f); err == nil {
			t.Fatal("принято: ", f)
		}
	}
	bad(v("off", "1")) // последняя, а VPN включён
	bad(v("url", "trojan://x@y:1"))
	bad(v("own", "1", "h_os", "Андроид"))
	bad(url.Values{"id": {"zz"}})
	c = load()
	c.Sources = append(c.Sources, Source{ID: "b2", URL: "trojan://demo@b.example.com:443#B"})
	bad(v("url", "https://"))
	ok(false, v("off", "1"))
	got = nil
	update()
	if sv := servers(load()); len(sv) != 1 || got != nil {
		t.Fatal("отключённая подписка работает", sv, got)
	}
	ok(true, v("off", "0"))
	if len(servers(c)) != 2 {
		t.Fatal("после включения нет прежних серверов")
	}
}
