package main

// WireGuard: файл .conf превращается в ссылку wireguard://, дальше всё работает как с обычной ссылкой.

import (
	"encoding/base64"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
)

func isConf(s string) bool { return strings.Contains(strings.ToLower(s), "[interface]") }

// wgKey — ключ из 32 байт в обычном base64
func wgKey(s string) (string, bool) {
	d, ok := b64(strings.ReplaceAll(s, " ", "+")) // «+» в параметрах ссылки читается как пробел
	return base64.StdEncoding.EncodeToString([]byte(d)), ok && len(d) == 32
}

func csv(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' })
}

// wgAll — туннель рассчитан на весь интернет (списки с исключениями тоже подходят)
func wgAll(allowed string) bool {
	for _, a := range []string{"1.1.1.1", "8.8.8.8", "77.88.8.8"} {
		for _, x := range csv(allowed) {
			if p, err := netip.ParsePrefix(x); err == nil && p.Contains(netip.MustParseAddr(a)) {
				return true
			}
		}
	}
	return false
}

// wgConf — файл .conf в ссылку
func wgConf(text, name string) (string, error) {
	iface, peers := map[string]string{}, []map[string]string{}
	cur := map[string]string{}
	for _, l := range strings.Split(strings.TrimPrefix(text, "\ufeff"), "\n") {
		l, _, _ = strings.Cut(l, "#")
		l = strings.TrimSpace(l)
		switch strings.ToLower(l) {
		case "[interface]":
			cur = iface
			continue
		case "[peer]":
			cur = map[string]string{}
			peers = append(peers, cur)
			continue
		}
		if k, v, ok := strings.Cut(l, "="); ok {
			k = strings.ToLower(strings.TrimSpace(k))
			if v = strings.TrimSpace(v); cur[k] != "" { // Address и AllowedIPs могут повторяться
				v = cur[k] + "," + v
			}
			cur[k] = v
		}
	}
	// у AmneziaWG другой вид пакетов, обычный WireGuard с таким сервером не соединится
	for k, def := range map[string]string{"s1": "0", "s2": "0", "s3": "0", "s4": "0", "h1": "1", "h2": "2", "h3": "3", "h4": "4"} {
		if v := iface[k]; v != "" && v != def {
			return "", fmt.Errorf("это файл AmneziaWG, он пока не поддерживается, нужен обычный WireGuard")
		}
	}
	if len(peers) == 0 {
		return "", fmt.Errorf("в файле нет раздела [Peer]")
	}
	var peer map[string]string
	for _, p := range peers {
		if wgAll(p["allowedips"]) {
			peer = p
			break
		}
	}
	if peer == nil {
		return "", fmt.Errorf("этот туннель не для всего интернета, в AllowedIPs нужно 0.0.0.0/0")
	}
	if peer["endpoint"] == "" {
		return "", fmt.Errorf("в файле нет адреса сервера (Endpoint)")
	}
	q := url.Values{}
	q.Set("publickey", peer["publickey"])
	q.Set("address", iface["address"])
	for k, v := range map[string]string{"presharedkey": peer["presharedkey"], "keepalive": peer["persistentkeepalive"], "mtu": iface["mtu"]} {
		if v != "" {
			q.Set(k, v)
		}
	}
	s := "wireguard://" + url.QueryEscape(iface["privatekey"]) + "@" + peer["endpoint"] + "?" + q.Encode()
	if name = strings.Join(strings.Fields(name), " "); name != "" {
		s += "#" + url.PathEscape(name)
	}
	_, _, err := link(s)
	return s, err
}

// wireguard — ссылка wireguard://ключ@адрес:порт?publickey=…&address=…
func wireguard(rest string) (M, string, error) {
	rest, frag, _ := strings.Cut(rest, "#")
	name, _ := url.PathUnescape(frag)
	rest, query, _ := strings.Cut(rest, "?")
	bad := func(s string) (M, string, error) { return nil, "", fmt.Errorf("WireGuard: %s", s) }
	i := strings.LastIndex(rest, "@") // в ключе бывает «/», поэтому не url.Parse
	if i < 0 {
		return bad("в ссылке нет ключа")
	}
	raw, err := url.PathUnescape(rest[:i])
	if err != nil {
		return bad("ссылка повреждена")
	}
	key, ok := wgKey(raw)
	if !ok {
		return bad("неверный закрытый ключ (PrivateKey)")
	}
	host, port, err := net.SplitHostPort(strings.TrimSuffix(rest[i+1:], "/"))
	if n, e := strconv.Atoi(port); err != nil || e != nil || host == "" || n < 1 || n > 65535 {
		return bad("неверный адрес сервера, нужен вид адрес:порт")
	}
	v, err := url.ParseQuery(query)
	if err != nil {
		return bad("ссылка повреждена")
	}
	q := map[string]string{}
	for k := range v {
		q[strings.ToLower(k)] = v.Get(k)
	}
	pub, ok := wgKey(q["publickey"])
	if !ok {
		return bad("неверный ключ сервера (PublicKey)")
	}
	peer := M{"publicKey": pub, "endpoint": net.JoinHostPort(host, port), "keepAlive": 25, "allowedIPs": []any{"0.0.0.0/0"}}
	if p := or(q["presharedkey"], q["psk"]); p != "" {
		if peer["preSharedKey"], ok = wgKey(p); !ok {
			return bad("неверный PresharedKey")
		}
	}
	if k := or(q["keepalive"], q["persistentkeepalive"]); k != "" {
		if n, err := strconv.Atoi(k); err == nil && n > 0 && n < 65536 {
			peer["keepAlive"] = n
		}
	}
	var addr []any // VPN страницы работает только с IPv4
	for _, a := range csv(or(q["address"], q["ip"])) {
		a, _, _ = strings.Cut(a, "/")
		if ip, err := netip.ParseAddr(a); err == nil && ip.Is4() {
			addr = append(addr, a+"/32")
		}
	}
	if len(addr) == 0 {
		return bad("нет адреса IPv4 в туннеле (Address)")
	}
	mtu := 1360
	if n, err := strconv.Atoi(q["mtu"]); err == nil && n >= 576 && n <= 1500 {
		mtu = n
	}
	set := M{"secretKey": key, "address": addr, "mtu": mtu, "domainStrategy": "ForceIPv4", "peers": []any{peer}}
	if l := csv(q["reserved"]); len(l) > 0 { // Cloudflare WARP
		var r []any
		for _, x := range l {
			n, err := strconv.Atoi(x)
			if err != nil || n < 0 || n > 255 {
				return bad("неверный параметр reserved")
			}
			r = append(r, n)
		}
		if len(r) != 3 {
			return bad("неверный параметр reserved")
		}
		set["reserved"] = r
	}
	return M{"protocol": "wireguard", "settings": set}, or(name, host), nil
}
