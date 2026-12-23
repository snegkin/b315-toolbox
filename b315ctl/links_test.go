package main

import (
	"encoding/base64"
	"testing"
)

func TestLinks(t *testing.T) {
	vm := "vmess://" + base64.StdEncoding.EncodeToString([]byte(`{"add":"a.test","port":"443","id":"u","net":"ws","path":"/p","tls":"tls","ps":"vm"}`))
	for _, c := range []struct{ url, proto, addr string }{
		{"vless://u@a.test:8443?type=ws&path=%2Fp&security=tls&sni=s.test#%D0%98%D0%BC%D1%8F", "vless", "a.test"},
		{"vless://u@[2001:db8::1]:443?security=reality&pbk=k&sni=s&sid=ab", "vless", "2001:db8::1"},
		{vm, "vmess", "a.test"},
		{"trojan://p%3Aw@a.test:443", "trojan", "a.test"},
		{"ss://" + base64.RawURLEncoding.EncodeToString([]byte("aes-128-gcm:p@ss")) + "@a.test:8388#s", "shadowsocks", "a.test"},
		{"ss://" + base64.StdEncoding.EncodeToString([]byte("aes-128-gcm:pw@a.test:8388")), "shadowsocks", "a.test"},
		{"hy2://p@a.test:443?sni=s", "hysteria", "a.test"},
	} {
		o, _, err := link(c.url)
		if err != nil {
			t.Errorf("%s: %v", c.url, err)
			continue
		}
		a, _, _ := endpoint(o)
		if o["protocol"] != c.proto || a != c.addr || !usable(o) {
			t.Errorf("%s: %v", c.url, o)
		}
		if toSing(Server{"x", false, str(o["protocol"]), o}) == nil {
			t.Errorf("%s: нет варианта sing-box", c.url)
		}
	}
	for _, u := range []string{"", "abc", "vless://a.test:1", "vmess://!!", "ss://!!", "wireguard://a@b:1"} {
		if _, _, err := link(u); err == nil {
			t.Errorf("%q принята", u)
		}
	}
}

func TestHapp(t *testing.T) {
	sub := `[{"remarks":"Сервер ОБХОД","outbounds":[{"protocol":"vless","settings":{"vnext":[{"address":"a.test","port":443,"users":[{"id":"u"}]}]}},{"protocol":"freedom"}]},
	{"remarks":"заглушка","outbounds":[{"protocol":"vless","settings":{"vnext":[{"address":"0.0.0.0","port":1,"users":[{"id":"u"}]}]}}]}]`
	for _, s := range []string{sub, base64.StdEncoding.EncodeToString([]byte("vless://u@a.test:443#ОБХОД\ntrojan://p@b.test:443#Обычный"))} {
		g, err := parse([]byte(s))
		if err != nil {
			t.Fatal(err)
		}
		if l := collect([][]group{g}); len(l) == 0 || !l[0].WL {
			t.Errorf("%v", l)
		}
	}
}
