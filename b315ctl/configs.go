package main

import (
	"fmt"
	"strings"
)

const (
	testURL = "https://www.gstatic.com/generate_204"
	// Проверка серверов: xray запускает её для всех сразу. На урезанной оператором скорости
	// они делят один канал, поэтому запрос короткий (http), а ждём долго. У sing-box предел
	// свой, 15 с, зато он проверяет по 10 серверов.
	pingURL   = "http://www.gstatic.com/generate_204"
	pingWait  = "30s"
	redirPort = 7895
	socksPort = 7896
	statPort  = 11111
	tunName   = "b315vpn"
)

var private = []any{"0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16", "172.16.0.0/12",
	"192.168.0.0/16", "224.0.0.0/4", "240.0.0.0/4", "::1/128", "fc00::/7", "fe80::/10"}

func groupsOf(sv []Server) (all, wl, rg []any) {
	for _, s := range sv {
		all = append(all, s.Tag)
		if s.WL {
			wl = append(wl, s.Tag)
		} else {
			rg = append(rg, s.Tag)
		}
	}
	return
}

func target(sv []Server, sel string) (string, bool) { // имя, это группа
	_, wl, rg := groupsOf(sv)
	switch {
	case sel == "whitelist" && len(wl) > 0, sel == "regular" && len(rg) > 0:
		return sel, true
	}
	for _, s := range sv {
		if s.Tag == sel {
			return sel, false
		}
	}
	return "auto", true
}

func xrayConfig(sv []Server, c *Conf) M {
	all, wl, rg := groupsOf(sv)
	var outs, bal []any
	for _, s := range sv {
		o := M{}
		for k, v := range s.Out {
			o[k] = v
		}
		o["tag"] = s.Tag
		if s.Proto == "wireguard" { // туннель внутри программы: маршруты роутера она не трогает
			w := M{"noKernelTun": true}
			for k, v := range obj(o["settings"]) {
				if k != "noKernelTun" {
					w[k] = v
				}
			}
			o["settings"] = w
		}
		if t := obj(obj(o["streamSettings"])["tlsSettings"]); t["allowInsecure"] != nil {
			// из свежего xray настройка убрана: без неё конфиг хотя бы загрузится
			st, nt := M{}, M{}
			for k, v := range obj(o["streamSettings"]) {
				st[k] = v
			}
			for k, v := range t {
				if k != "allowInsecure" {
					nt[k] = v
				}
			}
			st["tlsSettings"] = nt
			o["streamSettings"] = st
		}
		outs = append(outs, o)
	}
	add := func(tag string, pfx []any, m []any) {
		if len(m) > 0 {
			bal = append(bal, M{"tag": tag, "selector": pfx, "strategy": M{"type": "leastPing"}, "fallbackTag": m[0]})
		}
	}
	add("auto", []any{"wl/", "rg/"}, all)
	add("whitelist", []any{"wl/"}, wl)
	add("regular", []any{"rg/"}, rg)
	main := M{"ruleTag": "main", "network": "tcp,udp"}
	if t, g := target(sv, c.Select); g {
		main["balancerTag"] = t
	} else {
		main["outboundTag"] = t
	}
	sniff := M{"enabled": true, "destOverride": []any{"http", "tls", "quic"}, "routeOnly": true}
	outs = append(outs, M{"tag": "direct", "protocol": "freedom"})
	return M{
		"log":     M{"loglevel": "error", "access": "none"},
		"metrics": M{"tag": "metrics", "listen": fmt.Sprintf("127.0.0.1:%d", statPort)},
		"burstObservatory": M{"subjectSelector": []any{"wl/", "rg/"},
			"pingConfig": M{"destination": pingURL, "interval": "15m", "sampling": 1, "timeout": pingWait}},
		"inbounds": []any{
			M{"tag": "redir-in", "listen": "0.0.0.0", "port": redirPort, "protocol": "dokodemo-door",
				"settings": M{"network": "tcp", "followRedirect": true}, "sniffing": sniff},
			M{"tag": "tun-in", "port": 0, "protocol": "tun", "settings": M{"name": tunName, "mtu": 1400}, "sniffing": sniff},
			M{"tag": "socks-in", "listen": "127.0.0.1", "port": socksPort, "protocol": "socks", "settings": M{"udp": true}},
		},
		"outbounds": outs,
		"routing": M{"domainStrategy": "AsIs", "balancers": bal,
			"rules": []any{M{"ruleTag": "private", "ip": private, "outboundTag": "direct"}, main}},
	}
}

// toSing — outbound xray в формат sing-box; nil, если такое сочетание не поддерживается
func toSing(s Server) M {
	o := s.Out
	addr, port, u := endpoint(o)
	r := M{"tag": s.Tag, "server": addr, "server_port": port}
	st := obj(o["streamSettings"])
	switch s.Proto {
	case "vless":
		r["type"], r["uuid"], r["packet_encoding"] = "vless", str(u["id"]), "xudp"
		if f := str(u["flow"]); f != "" {
			r["flow"] = strings.TrimSuffix(f, "-udp443")
		}
		if e := str(u["encryption"]); e != "" && e != "none" {
			return nil
		}
	case "vmess":
		r["type"], r["uuid"], r["security"] = "vmess", str(u["id"]), or(str(u["security"]), "auto")
	case "trojan":
		r["type"], r["password"] = "trojan", str(u["password"])
	case "shadowsocks":
		r["type"], r["method"], r["password"] = "shadowsocks", str(u["method"]), str(u["password"])
	case "hysteria":
		r["type"], r["password"] = "hysteria2", str(obj(st["hysteriaSettings"])["auth"])
		for _, m := range list(obj(st["finalmask"])["udp"]) {
			if str(obj(m)["type"]) == "salamander" {
				r["obfs"] = M{"type": "salamander", "password": str(obj(obj(m)["settings"])["password"])}
			}
		}
	default:
		return nil
	}
	fp := func(m M) M { return M{"enabled": true, "fingerprint": or(str(m["fingerprint"]), "chrome")} }
	switch str(st["security"]) {
	case "", "none":
	case "reality":
		x := obj(st["realitySettings"])
		if str(x["publicKey"]) == "" {
			return nil
		}
		r["tls"] = M{"enabled": true, "server_name": str(x["serverName"]), "utls": fp(x),
			"reality": M{"enabled": true, "public_key": str(x["publicKey"]), "short_id": str(x["shortId"])}}
	case "tls":
		x := obj(st["tlsSettings"])
		t := M{"enabled": true, "server_name": or(str(x["serverName"]), addr)}
		if s.Proto != "hysteria" {
			t["utls"] = fp(x)
		}
		if a := list(x["alpn"]); len(a) > 0 {
			t["alpn"] = a
		}
		if b, _ := x["allowInsecure"].(bool); b {
			t["insecure"] = true
		}
		r["tls"] = t
	default:
		return nil
	}
	switch str(st["network"]) {
	case "", "tcp", "raw", "hysteria":
	case "ws":
		w := obj(st["wsSettings"])
		path, ed, has := strings.Cut(or(str(w["path"]), "/"), "?ed=")
		t := M{"type": "ws", "path": path}
		if has && num(ed) > 0 {
			t["max_early_data"], t["early_data_header_name"] = num(ed), "Sec-WebSocket-Protocol"
		}
		if h := or(str(w["host"]), str(obj(w["headers"])["Host"])); h != "" {
			t["headers"] = M{"Host": h}
		}
		r["transport"] = t
	case "grpc":
		r["transport"] = M{"type": "grpc", "service_name": str(obj(st["grpcSettings"])["serviceName"])}
	case "httpupgrade":
		w := obj(st["httpupgradeSettings"])
		r["transport"] = M{"type": "httpupgrade", "path": or(str(w["path"]), "/"), "host": str(w["host"])}
	default: // xhttp и прочее sing-box не умеет
		return nil
	}
	return r
}

func singConfig(sv []Server, c *Conf) (M, int) {
	var ok []Server
	var conv []any
	for _, s := range sv {
		if o := toSing(s); o != nil {
			ok, conv = append(ok, s), append(conv, o)
		}
	}
	if len(ok) == 0 {
		return nil, 0
	}
	all, wl, rg := groupsOf(ok)
	var outs []any
	add := func(tag string, m []any) {
		if len(m) > 0 {
			outs = append(outs, M{"type": "urltest", "tag": tag, "outbounds": m, "url": pingURL, "interval": "15m", "idle_timeout": "30m", "tolerance": 150})
		}
	}
	add("auto", all)
	add("whitelist", wl)
	add("regular", rg)
	outs = append(append(outs, conv...), M{"type": "direct", "tag": "direct"})
	t, _ := target(ok, c.Select)
	return M{
		"log": M{"level": "error", "timestamp": false},
		"dns": M{"servers": []any{M{"type": "udp", "tag": "sys", "server": "127.0.0.1"}}},
		"inbounds": []any{
			M{"type": "redirect", "tag": "redir-in", "listen": "0.0.0.0", "listen_port": redirPort},
			M{"type": "tun", "tag": "tun-in", "interface_name": tunName, "address": []any{"172.31.255.1/30"}, "mtu": 1400, "auto_route": false, "stack": "system"},
			M{"type": "mixed", "tag": "socks-in", "listen": "127.0.0.1", "listen_port": socksPort},
		},
		"outbounds": outs,
		"route": M{"rules": []any{M{"action": "sniff"}, M{"ip_is_private": true, "outbound": "direct"}},
			"final": t, "default_domain_resolver": "sys"},
		"experimental": M{"clash_api": M{"external_controller": fmt.Sprintf("127.0.0.1:%d", statPort)}},
	}, len(ok)
}
