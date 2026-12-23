package main

import (
	"net/url"
	"strings"
	"testing"
)

const (
	k1 = "+/v7+/v7+/v7+/v7+/v7+/v7+/v7+/v7+/v7+/v7+/s="
	k2 = "AQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQE="
)

func TestWireguard(t *testing.T) {
	conf := "\ufeff[Interface]\r\nPrivateKey = " + k1 + "\r\nAddress = 10.8.0.2/24, fd00::2/64\r\nDNS = 1.1.1.1\r\nMTU=1300\r\n\r\n[Peer]\r\n# сервер\r\nPublicKey = " + k2 +
		"\r\nPresharedKey = " + k1 + "\r\nAllowedIPs = 0.0.0.0/0, ::/0\r\nEndpoint = wg.test:51820\r\nPersistentKeepalive = 15\r\n"
	s, err := wgConf(conf, "Мой дом")
	if err != nil || strings.ContainsAny(s, " \r\n") {
		t.Fatalf("%q %v", s, err)
	}
	for _, u := range []string{s, "wg://" + k1 + "@wg.test:51820?publicKey=" + k2 + "&address=10.8.0.2&presharedkey=" + k1 + "&mtu=1300&keepalive=15#x",
		"wireguard://" + url.QueryEscape(k1) + "@wg.test:51820/?publickey=" + url.QueryEscape(k2) + "&address=10.8.0.2/32&psk=" + url.QueryEscape(k1) + "&mtu=1300&keepalive=15&reserved=1,2,3"} {
		o, _, err := link(u)
		if err != nil || !usable(o) {
			t.Errorf("%s: %v %v", u, o, err)
			continue
		}
		p, set := obj(list(obj(o["settings"])["peers"])[0]), obj(o["settings"])
		if a, n, _ := endpoint(o); a != "wg.test" || n != 51820 || set["secretKey"] != k1 || p["publicKey"] != k2 || p["preSharedKey"] != k1 ||
			p["keepAlive"] != 15 || set["mtu"] != 1300 || len(list(set["address"])) != 1 {
			t.Errorf("%s: %v", u, o)
		}
		if toSing(Server{"x", false, "wireguard", o}) != nil {
			t.Error("sing-box собран без gvisor")
		}
	}
	if _, n, _ := link(s); n != "Мой дом" {
		t.Errorf("имя %q", n)
	}
	g, _ := parse([]byte(s))
	if l := collect([][]group{g}); len(l) != 1 || l[0].Tag != "rg/Мой дом" {
		t.Errorf("%v", l)
	}
	r := func(a, b string) string { return strings.Replace(conf, a, b, 1) }
	if _, err := wgConf(r("0.0.0.0/0, ::/0", "0.0.0.0/5, 8.0.0.0/7, 64.0.0.0/3"), ""); err != nil {
		t.Errorf("список с исключениями: %v", err)
	}
	if _, err := wgConf(r("DNS", "Jc = 4\r\nS1 = 0\r\nH1 = 1\r\nDNS"), ""); err != nil {
		t.Errorf("совместимый файл Amnezia: %v", err)
	}
	for n, c := range map[string]string{"amnezia": r("DNS", "S1 = 55\r\nDNS"), "сеть": r("0.0.0.0/0, ::/0", "192.168.1.0/24"), "нет endpoint": r("Endpoint", "X"),
		"порт": r(":51820", ""), "ключ": r(k1, "abc"), "нет peer": r("[Peer]", ""), "нет ipv4": r("10.8.0.2/24, ", "")} {
		if s, err := wgConf(c, ""); err == nil {
			t.Errorf("%s: принят %s", n, s)
		} else {
			t.Log(n, "→", err)
		}
	}
}
