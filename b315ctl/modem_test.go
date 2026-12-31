package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
)

func TestModem(t *testing.T) {
	var last, added string
	gets, lost, cur := 0, 0, "1"
	apnWait = 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		w.Header().Set("__RequestVerificationToken", "t")
		x := "<response>OK</response>"
		if r.Method == "POST" {
			last = string(b)
		}
		switch r.URL.Path {
		case "/api/ussd/get":
			if gets++; gets == 1 {
				x = "<error><code>111019</code></error>"
			} else {
				x = "<response><content>Баланс: 1 р.</content></response>"
			}
		case "/api/ussd/status":
			x = "<response><result>1</result></response>"
		case "/api/device/antenna_settings":
			if r.Method == "GET" {
				x = "<response><antenna_type>3</antenna_type></response>"
			}
		case "/api/device/antenna_status":
			x = "<response><antenna1_status>1</antenna1_status><antenna2_status>0</antenna2_status></response>"
		case "/api/dialup/profiles":
			if strings.Contains(last, "<Modify>1</Modify>") && r.Method == "POST" {
				added, cur = last, "3" // так ведёт себя роутер
			} else if i := strings.Index(last, "<SetDefault>"); r.Method == "POST" && last[i+12] != '0' {
				if lost++; lost%2 == 0 { // первый запрос теряется
					cur = last[i+12 : i+13]
				}
			}
			if r.Method == "GET" {
				x = `<response><CurrentProfile>` + cur + `</CurrentProfile><Profiles><Profile><Index>1</Index><Name>MegaFon</Name><ApnName>internet</ApnName><Password>x</Password><ReadOnly>2</ReadOnly></Profile><Profile><Index>2</Index><Name>My</Name><ApnName>a.b</ApnName><ReadOnly>0</ReadOnly></Profile></Profiles></response>`
			}
		}
		io.WriteString(w, x)
	}))
	defer s.Close()
	u, p, ho := hlURL, hlSess, hlHost
	hlURL, hlSess, hlHost = s.URL, filepath.Join(t.TempDir(), "s"), ""
	defer func() { hlURL, hlSess, hlHost = u, p, ho }()
	h := &hilink{Cookie: "SessionID=x", Tokens: []string{"a", "b", "c", "d", "e", "f"}}
	v := func(kv ...string) url.Values {
		f := url.Values{}
		for i := 0; i < len(kv); i += 2 {
			f.Set(kv[i], kv[i+1])
		}
		return f
	}
	if r, err := ussdSend(h, v("code", "*100#")); err != nil || r["text"] != "Баланс: 1 р." || r["more"] != true || !strings.Contains(last, "<content>*100#</content><codeType>CodeType</codeType>") {
		t.Fatal(r, err, last)
	}
	if _, err := ussdSend(h, v("code", "<b>")); err == nil {
		t.Fatal("принят неверный код")
	}
	r, err := apnMain(h, "apn", nil)
	if err != nil || r["cur"] != 1 || len(r["list"].([]any)) != 2 {
		t.Fatal(r, err)
	}
	if m := r["list"].([]any)[0].(M); m["ro"] != true || m["pass"] != nil {
		t.Fatal(m)
	}
	for _, c := range []struct {
		a  string
		f  url.Values
		ok bool
		x  string
	}{
		{"apnuse", v("id", "2"), true, "<Delete>0</Delete><SetDefault>2</SetDefault><Modify>0</Modify></request>"},
		{"apnuse", v("id", "1"), true, "<SetDefault>1<"},
		{"apnuse", v("id", "7"), false, ""},
		{"apndel", v("id", "1"), false, ""},
		{"apndel", v("id", "2"), true, "<Delete>2</Delete><SetDefault>0</SetDefault>"},
		{"apnadd", v("apn", "internet.x", "auth", "1", "ip", "2"), true, "<Modify>1</Modify><Profile><Index></Index><IsValid>1</IsValid><Name>internet.x</Name><ApnIsStatic>1</ApnIsStatic><ApnName>internet.x</ApnName>"},
		{"apnadd", v("apn", "a b"), false, ""},
		{"apnadd", v("apn", "a", "name", "My"), false, ""},
	} {
		_, err := apnMain(h, c.a, c.f)
		if c.a == "apnadd" && c.ok {
			if !strings.Contains(last, "<SetDefault>1</SetDefault><Modify>0</Modify>") {
				t.Error("прежняя точка не возвращена", last)
			}
			last = added
		}
		if (err == nil) != c.ok || c.ok && !strings.Contains(last, c.x) {
			t.Error(c.a, c.f, err, last)
		}
	}
	if r, err := antenna(h, "antset", v("type", "0")); err != nil || r["type"] != 3 || !strings.Contains(last, "<antenna_type>0</antenna_type>") {
		t.Error(r, err, last)
	}
	if _, err := antenna(h, "antset", v("type", "9")); err == nil {
		t.Error("принят неверный тип антенны")
	}
}

func TestStockUpd(t *testing.T) {
	auto, force, last, stuck, old := "1", "1", "", false, false
	h := fakeStock(t, func(path, body string) string {
		if old {
			return "<error><code>100002</code></error>"
		}
		if body != "" {
			last = body
			if !stuck {
				for k, p := range map[string]*string{"auto_update": &auto, "server_force_enable": &force} {
					if _, v, ok := strings.Cut(body, "<"+k+">"); ok {
						*p = v[:1]
					}
				}
			}
			return "<response>OK</response>"
		}
		if strings.HasSuffix(path, "autoupdate-config") {
			return "<response><auto_update>" + auto + "</auto_update><ui_download>0</ui_download></response>"
		}
		return "<response><autoUpdateInterval>7</autoUpdateInterval><server_force_enable>" + force + "</server_force_enable></response>"
	})
	if r, err := stockUpd(h, "stock", nil); err != nil || r["auto"] != 1 || r["force"] != 1 || last != "" {
		t.Fatal(r, err, last)
	}
	if r, err := stockUpd(h, "stockset", url.Values{"auto": {"1"}, "force": {"0"}}); err != nil || r["auto"] != 1 || r["force"] != 0 || !strings.Contains(last, "<autoUpdateInterval>7</autoUpdateInterval><server_force_enable>0<") {
		t.Fatal(r, err, last)
	}
	if r, err := stockUpd(h, "stockset", url.Values{"auto": {"0"}, "force": {"0"}}); err != nil || r["auto"] != 0 || !strings.Contains(last, "<auto_update>0</auto_update><ui_download>0<") {
		t.Fatal(r, err, last)
	}
	if _, err := stockUpd(h, "stockset", url.Values{"auto": {"5"}}); err == nil {
		t.Error("принято неверное значение")
	}
	stuck = true
	if _, err := stockUpd(h, "stockset", url.Values{"force": {"1"}}); err == nil {
		t.Error("не замечено, что роутер не сохранил настройку")
	}
	force = ""
	if r, err := stockUpd(h, "stock", nil); err != nil || r["auto"] != 0 || r["force"] != -1 {
		t.Error(r, err)
	}
	old = true
	if _, err := stockUpd(h, "stock", nil); err == nil {
		t.Error("прошивка без таких настроек")
	}
}

func fakeStock(t *testing.T, f func(path, body string) string) *hilink {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		w.Header().Set("__RequestVerificationToken", "t")
		io.WriteString(w, f(r.URL.Path, string(b)))
	}))
	u, p, ho := hlURL, hlSess, hlHost
	hlURL, hlSess, hlHost = s.URL, filepath.Join(t.TempDir(), "s"), ""
	t.Cleanup(func() { s.Close(); hlURL, hlSess, hlHost = u, p, ho })
	return &hilink{Cookie: "SessionID=x", Tokens: []string{"a", "b", "c", "d", "e", "f", "g", "h"}}
}
