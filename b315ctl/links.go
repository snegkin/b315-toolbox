package main

// Разбор подписок и ссылок в outbounds формата xray. Правила отбора серверов — как в RF5G Toolbox
// (convert.uc): серверы Happ берутся как есть, обход белых списков узнаётся по названию.

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
)

type M = map[string]any

type Server struct {
	Tag   string
	WL    bool
	Proto string
	Out   M // outbound xray
}

const perRemark, perRemarkWL = 3, 30

var protocols = map[string]bool{"vless": true, "vmess": true, "trojan": true, "shadowsocks": true, "hysteria": true, "wireguard": true}

func str(v any) string { s, _ := v.(string); return s }
func obj(v any) M      { m, _ := v.(M); return m }
func list(v any) []any { l, _ := v.([]any); return l }
func num(v any) int {
	switch x := v.(type) {
	case float64:
		return int(x)
	case int:
		return x
	case string:
		n, _ := strconv.Atoi(x)
		return n
	}
	return 0
}

func isWL(n string) bool {
	return strings.Contains(n, "глушилок") || strings.Contains(n, "ОБХОД") || strings.Contains(n, "( БС )")
}

// endpoint — адрес, порт и первый пользователь outbound любого вида записи
func endpoint(o M) (addr string, port int, user M) {
	s := obj(o["settings"])
	if l := list(s["peers"]); len(l) > 0 { // wireguard
		h, p, _ := net.SplitHostPort(str(obj(l[0])["endpoint"]))
		return h, num(p), s
	}
	v := s
	if l := list(s["vnext"]); len(l) > 0 {
		v = obj(l[0])
	} else if l := list(s["servers"]); len(l) > 0 {
		v = obj(l[0])
	}
	user = v
	if u := list(v["users"]); len(u) > 0 {
		user = obj(u[0])
	}
	return str(v["address"]), num(v["port"]), user
}

func usable(o M) bool {
	if !protocols[str(o["protocol"])] {
		return false
	}
	a, p, _ := endpoint(o)
	if a == "" || a == "0.0.0.0" || p < 1 || p > 65535 {
		return false
	}
	return str(obj(obj(o["streamSettings"])["sockopt"])["dialerProxy"]) == "" && o["proxySettings"] == nil
}

type group struct {
	name string
	outs []M
}

func b64(s string) (string, bool) {
	s = strings.TrimRight(strings.Join(strings.Fields(s), ""), "=")
	s = strings.NewReplacer("-", "+", "_", "/").Replace(s)
	b, err := base64.RawStdEncoding.DecodeString(s)
	return string(b), err == nil
}

// parse — содержимое подписки: JSON Happ (массив или один конфиг), список ссылок, он же в base64
func parse(data []byte) ([]group, error) {
	t := strings.TrimSpace(strings.TrimPrefix(string(data), "\ufeff"))
	if strings.HasPrefix(t, "[") || strings.HasPrefix(t, "{") {
		var arr []M
		if t[0] == '{' {
			var one M
			if err := json.Unmarshal([]byte(t), &one); err != nil {
				return nil, err
			}
			arr = []M{one}
		} else if err := json.Unmarshal([]byte(t), &arr); err != nil {
			return nil, err
		}
		var gs []group
		for _, c := range arr {
			g := group{name: strings.Join(strings.Fields(str(c["remarks"])), " ")}
			for _, o := range list(c["outbounds"]) {
				if m := obj(o); usable(m) {
					g.outs = append(g.outs, m)
				}
			}
			gs = append(gs, g)
		}
		return gs, nil
	}
	if !strings.Contains(t, "://") {
		if d, ok := b64(t); ok {
			t = d
		}
	}
	var gs []group
	for _, l := range strings.Fields(t) {
		if o, name, err := link(l); err == nil && usable(o) {
			gs = append(gs, group{name, []M{o}})
		}
	}
	return gs, nil
}

// link — одна ссылка сервера
func link(s string) (M, string, error) {
	s = strings.TrimSpace(s)
	scheme, rest, ok := strings.Cut(s, "://")
	if !ok {
		return nil, "", fmt.Errorf("это не ссылка")
	}
	switch strings.ToLower(scheme) {
	case "vmess":
		return vmess(rest)
	case "ss":
		return ss(s, rest)
	case "wireguard", "wg":
		return wireguard(rest)
	case "vless", "trojan", "hysteria2", "hy2":
	default:
		return nil, "", fmt.Errorf("неизвестный вид ссылки: %.12s", scheme)
	}
	u, err := url.Parse(s)
	if err != nil || u.Hostname() == "" || u.User == nil {
		return nil, "", fmt.Errorf("ссылка повреждена")
	}
	q := u.Query()
	port, _ := strconv.Atoi(u.Port())
	if port == 0 {
		port = 443
	}
	name := u.Fragment
	if name == "" {
		name = u.Hostname()
	}
	id := u.User.Username()
	if p, has := u.User.Password(); has {
		id += ":" + p
	}
	switch strings.ToLower(scheme) {
	case "vless":
		usr := M{"id": id, "encryption": or(q.Get("encryption"), "none")}
		if f := q.Get("flow"); f != "" {
			usr["flow"] = f
		}
		return M{"protocol": "vless", "settings": M{"vnext": []any{M{"address": u.Hostname(), "port": port, "users": []any{usr}}}},
			"streamSettings": stream(q, u.Hostname(), "none")}, name, nil
	case "trojan":
		return M{"protocol": "trojan", "settings": M{"servers": []any{M{"address": u.Hostname(), "port": port, "password": id}}},
			"streamSettings": stream(q, u.Hostname(), "tls")}, name, nil
	}
	tls := M{"serverName": or(q.Get("sni"), u.Hostname()), "alpn": []any{"h3"}}
	if q.Get("insecure") == "1" {
		tls["allowInsecure"] = true
	}
	st := M{"network": "hysteria", "security": "tls", "tlsSettings": tls, "hysteriaSettings": M{"version": 2, "auth": id}}
	if q.Get("obfs") == "salamander" {
		st["finalmask"] = M{"udp": []any{M{"type": "salamander", "settings": M{"password": q.Get("obfs-password")}}}}
	}
	return M{"protocol": "hysteria", "settings": M{"version": 2, "address": u.Hostname(), "port": port}, "streamSettings": st}, name, nil
}

func or(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func stream(q url.Values, host, sec string) M {
	net := or(q.Get("type"), "tcp")
	if net == "raw" {
		net = "tcp"
	}
	st := M{"network": net, "security": or(q.Get("security"), sec)}
	fp := or(q.Get("fp"), "chrome")
	switch st["security"] {
	case "tls":
		t := M{"serverName": or(q.Get("sni"), or(q.Get("host"), host)), "fingerprint": fp}
		if a := q.Get("alpn"); a != "" {
			var l []any
			for _, x := range strings.Split(a, ",") {
				l = append(l, x)
			}
			t["alpn"] = l
		}
		if q.Get("allowInsecure") == "1" || q.Get("insecure") == "1" {
			t["allowInsecure"] = true
		}
		st["tlsSettings"] = t
	case "reality":
		r := M{"serverName": q.Get("sni"), "fingerprint": fp, "publicKey": q.Get("pbk"), "shortId": q.Get("sid"), "spiderX": q.Get("spx")}
		if v := q.Get("pqv"); v != "" {
			r["mldsa65Verify"] = v
		}
		st["realitySettings"] = r
	}
	switch net {
	case "ws":
		st["wsSettings"] = M{"path": or(q.Get("path"), "/"), "host": q.Get("host")}
	case "grpc":
		st["grpcSettings"] = M{"serviceName": q.Get("serviceName"), "authority": q.Get("authority")}
	case "httpupgrade":
		st["httpupgradeSettings"] = M{"path": or(q.Get("path"), "/"), "host": q.Get("host")}
	case "xhttp", "splithttp":
		st["network"] = "xhttp"
		x := M{"path": or(q.Get("path"), "/"), "host": q.Get("host"), "mode": or(q.Get("mode"), "auto")}
		var extra M
		if json.Unmarshal([]byte(q.Get("extra")), &extra) == nil && extra != nil {
			x["extra"] = extra
		}
		st["xhttpSettings"] = x
	}
	return st
}

func vmess(rest string) (M, string, error) {
	d, ok := b64(rest)
	var v M
	if !ok || json.Unmarshal([]byte(d), &v) != nil {
		return nil, "", fmt.Errorf("ссылка vmess повреждена")
	}
	q := url.Values{}
	q.Set("type", or(str(v["net"]), "tcp"))
	for k, f := range map[string]string{"host": "host", "path": "path", "sni": "sni", "fp": "fp", "alpn": "alpn", "security": "tls"} {
		q.Set(k, str(v[f]))
	}
	q.Set("serviceName", str(v["path"]))
	a := str(v["add"])
	return M{"protocol": "vmess", "settings": M{"vnext": []any{M{"address": a, "port": num(v["port"]),
		"users": []any{M{"id": str(v["id"]), "alterId": 0, "security": or(str(v["scy"]), "auto")}}}}},
		"streamSettings": stream(q, a, "none")}, or(str(v["ps"]), a), nil
}

func ss(s, rest string) (M, string, error) {
	rest, frag, _ := strings.Cut(rest, "#")
	name, _ := url.PathUnescape(frag)
	rest, query, _ := strings.Cut(rest, "?")
	if strings.Contains(query, "plugin=") {
		return nil, "", fmt.Errorf("ss с плагином не поддерживается")
	}
	rest = strings.TrimSuffix(rest, "/")
	if !strings.Contains(rest, "@") {
		d, ok := b64(rest)
		if !ok {
			return nil, "", fmt.Errorf("ссылка ss повреждена")
		}
		rest = d
	}
	i := strings.LastIndex(rest, "@")
	if i < 0 {
		return nil, "", fmt.Errorf("ссылка ss повреждена")
	}
	cred, hp := rest[:i], rest[i+1:]
	if !strings.Contains(cred, ":") {
		d, ok := b64(cred)
		if !ok {
			return nil, "", fmt.Errorf("ссылка ss повреждена")
		}
		cred = d
	} else if d, err := url.PathUnescape(cred); err == nil {
		cred = d
	}
	method, pass, _ := strings.Cut(cred, ":")
	u, err := url.Parse("ss://" + hp)
	if err != nil {
		return nil, "", fmt.Errorf("ссылка ss повреждена")
	}
	port, _ := strconv.Atoi(u.Port())
	return M{"protocol": "shadowsocks", "settings": M{"servers": []any{M{"address": u.Hostname(), "port": port, "method": method, "password": pass}}}},
		or(name, u.Hostname()), nil
}

// collect — серверы всех источников с уникальными тегами wl/… и rg/…
func collect(srcs [][]group) []Server {
	seen, tags := map[string]bool{}, map[string]bool{}
	var res []Server
	for _, gs := range srcs {
		for _, g := range gs {
			name := or(g.name, "server")
			wl := isWL(name)
			limit, pfx := perRemark, "rg/"
			if wl {
				limit, pfx = perRemarkWL, "wl/"
			}
			n := 0
			for _, o := range g.outs {
				k, _ := json.Marshal([]any{o["protocol"], o["settings"], o["streamSettings"]})
				if seen[string(k)] || n >= limit {
					continue
				}
				n++
				tag := pfx + name
				if len(g.outs) > 1 || tags[tag] {
					tag = fmt.Sprintf("%s%s #%d", pfx, name, n)
				}
				for tags[tag] {
					tag += "+"
				}
				seen[string(k)], tags[tag] = true, true
				res = append(res, Server{tag, wl, str(o["protocol"]), o})
			}
		}
	}
	return res
}
