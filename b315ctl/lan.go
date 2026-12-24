package main

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/hex"
	"encoding/xml"
	"math/big"
	"net"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
)

// DHCP и сети Wi-Fi: настройки хранит и применяет заводская программа.

type dhcp struct {
	XMLName            xml.Name `xml:"request"`
	DhcpIPAddress      string
	DhcpLanNetmask     string
	DhcpStatus         int
	DhcpStartIPAddress string
	DhcpEndIPAddress   string
	DhcpLeaseTime      int
	DnsStatus          int // 1 — адрес DNS выдаёт сам роутер
	PrimaryDns         string
	SecondaryDns       string
	ShowDnsSetting     int
}

func dhcpGet(h *hilink) (dhcp, error) {
	b, err := h.call("/api/dhcp/settings", nil)
	if err != nil {
		return dhcp{}, err
	}
	var d dhcp
	// имя корня в ответе и в запросе разное
	s := strings.Replace(strings.Replace(string(b), "<response>", "<request>", 1), "</response>", "</request>", 1)
	if xml.Unmarshal([]byte(s), &d) != nil || net.ParseIP(d.DhcpIPAddress).To4() == nil {
		return dhcp{}, hlMsg("Не удалось прочитать настройки DHCP")
	}
	return d, nil
}

func lastOctet(s string) int {
	n, _ := strconv.Atoi(s[strings.LastIndex(s, ".")+1:])
	return n
}

func dhcpMain(h *hilink, a string, f url.Values) (M, error) {
	d, err := dhcpGet(h)
	if err != nil {
		return nil, err
	}
	pre := d.DhcpIPAddress[:strings.LastIndex(d.DhcpIPAddress, ".")+1]
	if a == "dhcp" {
		dns := []string{}
		if d.DnsStatus == 0 {
			for _, s := range []string{d.PrimaryDns, d.SecondaryDns} {
				if s != "" {
					dns = append(dns, s)
				}
			}
		}
		return M{"on": d.DhcpStatus == 1, "net": strings.TrimSuffix(pre, "."), "mask": d.DhcpLanNetmask, "ip": d.DhcpIPAddress, "from": lastOctet(d.DhcpStartIPAddress),
			"to": lastOctet(d.DhcpEndIPAddress), "lease": d.DhcpLeaseTime, "dns": dns}, nil
	}
	if d.DhcpLanNetmask != "255.255.255.0" {
		return nil, hlMsg("Здесь настраивается только сеть с маской 255.255.255.0")
	}
	if d.DhcpStatus = 0; f.Get("on") == "1" {
		from, e1 := strconv.Atoi(f.Get("from"))
		to, e2 := strconv.Atoi(f.Get("to"))
		me := lastOctet(d.DhcpIPAddress)
		if e1 != nil || e2 != nil || from < 1 || to > 254 || from > to {
			return nil, hlMsg("Диапазон: числа от 1 до 254, первое не больше второго")
		}
		if from <= me && me <= to {
			return nil, hlMsg("В диапазон попал адрес самого роутера")
		}
		lease, _ := strconv.Atoi(f.Get("lease"))
		if lease < 86400 || lease > 604800 {
			return nil, hlMsg("Срок аренды: от 1 до 7 дней")
		}
		d.DhcpStatus, d.DhcpLeaseTime = 1, lease
		d.DhcpStartIPAddress, d.DhcpEndIPAddress = pre+strconv.Itoa(from), pre+strconv.Itoa(to)
		p, s := strings.TrimSpace(f.Get("dns1")), strings.TrimSpace(f.Get("dns2"))
		if p == "" {
			p, s = s, ""
		}
		for _, x := range []string{p, s} {
			if ip := net.ParseIP(x); x != "" && (ip == nil || ip.To4() == nil || ip.IsUnspecified() || ip.IsMulticast() || ip.IsLoopback()) {
				return nil, hlMsg("DNS-сервер: нужен адрес вида 1.1.1.1")
			}
		}
		d.PrimaryDns, d.SecondaryDns, d.DnsStatus = p, s, 0
		if p == "" {
			d.DnsStatus = 1
		}
	}
	d.ShowDnsSetting = 1
	if _, err := h.call("/api/dhcp/settings", d); err != nil {
		return nil, err
	}
	return M{"ok": 1}, nil
}

// сеть Wi-Fi как есть: заводская программа ждёт назад все поля в том же порядке
type node struct {
	XMLName xml.Name
	V       string `xml:",chardata"`
}
type ssid struct {
	N []node `xml:",any"`
}

func (s *ssid) get(k string) string {
	for _, n := range s.N {
		if n.XMLName.Local == k {
			return n.V
		}
	}
	return ""
}

func (s *ssid) set(k, v string) {
	for i := range s.N {
		if s.N[i].XMLName.Local == k {
			s.N[i].V = v
			return
		}
	}
	s.N = append(s.N, node{XMLName: xml.Name{Local: k}, V: v})
}

func ssids(h *hilink) ([]ssid, error) {
	b, err := h.call("/api/wlan/multi-basic-settings", nil)
	if err != nil {
		return nil, err
	}
	var r struct {
		S []ssid `xml:"Ssids>Ssid"`
	}
	if xml.Unmarshal(b, &r) != nil || len(r.S) == 0 {
		return nil, hlMsg("Не удалось прочитать настройки Wi-Fi")
	}
	return r.S, nil
}

var secret = regexp.MustCompile(`^(Mix)?WifiWpapsk$|^WifiWep(128)?Key\d$`)

var ssidRe = regexp.MustCompile(`^[A-Za-z0-9._-]([A-Za-z0-9._ -]{0,30}[A-Za-z0-9._-])?$`)

// запятая и другие знаки, которые заводская страница в паролях не принимает
var pskRe = regexp.MustCompile("^[!#$()*./0-9=@A-Z\\[\\]^_`a-z{|}~-][ !#$()*./0-9=@A-Z\\[\\]^_`a-z{|}~-]{7,62}$")

// Сети, которым пароль уже задали здесь: иначе у выключенной сети он неизвестно какой.
var wifiSet = "/data/webui/wifi_set"

// пароль уходит так же, как с заводской страницы: base64, затем RSA и шестнадцатеричная запись
func encrypt(h *hilink, s string) (string, error) {
	b, err := h.call("/api/webserver/publickey", nil)
	if err != nil {
		return "", err
	}
	var k struct {
		N string `xml:"encpubkeyn"`
		E string `xml:"encpubkeye"`
	}
	xml.Unmarshal(b, &k)
	n, ok := new(big.Int).SetString(k.N, 16)
	e, err := strconv.ParseInt(k.E, 16, 32)
	if !ok || err != nil {
		return "", hlMsg("Роутер не дал ключ для передачи пароля")
	}
	c, err := rsa.EncryptPKCS1v15(rand.Reader, &rsa.PublicKey{N: n, E: int(e)}, []byte(base64.StdEncoding.EncodeToString([]byte(s))))
	if err != nil {
		return "", hlMsg("Роутер не дал ключ для передачи пароля")
	}
	return hex.EncodeToString(c), nil
}

func wifiMain(h *hilink, a string, f url.Values) (M, error) {
	l, err := ssids(h)
	if err != nil {
		return nil, err
	}
	set, _ := os.ReadFile(wifiSet)
	known := func(i int) bool { return i == 0 || strings.Contains(string(set), strconv.Itoa(i)) }
	wpa := func(s string) bool { return strings.HasPrefix(s, "WPA") }
	if a == "wifi" {
		o := []any{}
		for i := range l {
			s := &l[i]
			n, _ := strconv.Atoi(s.get("WifiAssociatedStationNum"))
			o = append(o, M{"on": s.get("WifiEnable") == "1", "name": s.get("WifiSsid"), "hide": s.get("WifiBroadcast") == "1", "iso": s.get("WifiIsolate") == "1",
				"auth": s.get("WifiAuthmode"), "n": n, "known": known(i) && wpa(s.get("WifiAuthmode"))})
		}
		return M{"list": o}, nil
	}
	if a == "wifioff" { // перед удалением: без наших правил отделённые сети открылись бы в домашнюю
		n := 0
		for i := 1; i < len(l); i++ {
			if strings.Contains(f.Get("ids"), strconv.Itoa(i)) && l[i].get("WifiEnable") == "1" {
				l[i].set("WifiEnable", "0")
				n++
			}
		}
		if n == 0 {
			return M{"ok": 1}, nil
		}
		noSecrets(l)
		return wifiPost(h, l)
	}
	id, err := strconv.Atoi(f.Get("id"))
	if err != nil || id < 0 || id >= len(l) {
		return nil, hlMsg("Сеть не найдена")
	}
	s := &l[id]
	flag := func(k string) string {
		if f.Get(k) == "1" {
			return "1"
		}
		return "0"
	}
	was := s.get("WifiAuthmode")
	wasOn := s.get("WifiEnable") == "1"
	name, auth, pass := strings.TrimSpace(f.Get("name")), f.Get("auth"), f.Get("pass")
	if !ssidRe.MatchString(name) {
		return nil, hlMsg("Имя сети: до 32 символов, латиница, цифры, пробел, точка, дефис и подчёркивание")
	}
	for i := range l {
		if i != id && l[i].get("WifiSsid") == name {
			return nil, hlMsg("Сеть с таким именем уже есть")
		}
	}
	switch auth {
	case "WPA2-PSK":
		s.set("WifiWpaencryptionmodes", "AES")
	case "WPA/WPA2-PSK":
		s.set("WifiWpaencryptionmodes", "MIX")
	case "OPEN":
		s.set("WifiBasicencryptionmodes", "NONE")
		pass = ""
	default:
		if auth != was { // старые способы защиты только сохраняем
			return nil, hlMsg("Неверная настройка")
		}
		pass = ""
	}
	if pass != "" && !pskRe.MatchString(pass) {
		return nil, hlMsg("Пароль Wi-Fi: от 8 до 63 символов, латиница, цифры и знаки, кроме кавычек, обратной черты и , : ; & + ? < >. Пробел в начале нельзя")
	}
	if pass == "" && wpa(auth) && flag("on") == "1" && (!wpa(was) || !known(id) && !wasOn) {
		return nil, hlMsg("Задайте пароль этой сети")
	}
	s.set("WifiEnable", flag("on"))
	s.set("WifiSsid", name)
	s.set("WifiBroadcast", flag("hide"))
	s.set("WifiIsolate", flag("iso"))
	s.set("WifiAuthmode", auth)
	noSecrets(l)
	if pass != "" {
		c, err := encrypt(h, pass)
		if err != nil {
			return nil, err
		}
		s.set("WifiWpapsk", c)
		h.Enc = "WifiWpapsk,"
		defer func() { h.Enc = "" }()
	}
	if _, err := wifiPost(h, l); err != nil {
		return nil, err
	}
	if pass != "" && !known(id) {
		write(wifiSet, append(set, strconv.Itoa(id)...))
	}
	return M{"ok": 1}, nil
}

// пароли без изменений не отправляются
func noSecrets(l []ssid) {
	for i := range l {
		k := l[i].N[:0]
		for _, n := range l[i].N {
			if !secret.MatchString(n.XMLName.Local) {
				k = append(k, n)
			}
		}
		l[i].N = k
	}
}

func wifiPost(h *hilink, l []ssid) (M, error) {
	r := struct {
		XMLName     xml.Name `xml:"request"`
		S           []ssid   `xml:"Ssids>Ssid"`
		WifiRestart int
	}{S: l, WifiRestart: 1}
	if _, err := h.call("/api/wlan/multi-basic-settings", r); err != nil {
		return nil, err
	}
	return M{"ok": 1}, nil
}
