// b315ctl — помощник страницы роутера B315s-22: VPN (xray и sing-box), SMS и AT-команды.
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

var dir = or(os.Getenv("VPN_DIR"), "/data/webui/vpn")

const run = "/var/vpn"

type Source struct {
	ID     string `json:"id"`
	URL    string `json:"url"`
	Name   string `json:"name,omitempty"`   // своё название
	Via    bool   `json:"via,omitempty"`    // скачивать только через VPN
	Off    bool   `json:"off,omitempty"`    // временно отключена
	Status string `json:"status,omitempty"` // ok | fail | empty | novpn
	Why    string `json:"why,omitempty"`    // почему не скачалась напрямую
	Count  int    `json:"count,omitempty"`
	Time   int64  `json:"time,omitempty"`

	Headers map[string]string `json:"headers,omitempty"` // свои данные HWID, чего нет, берётся из общих
}

type Conf struct {
	On      bool              `json:"on"`
	Core    string            `json:"core"`
	Select  string            `json:"select"`
	OnlyWL  bool              `json:"only_wl"`
	Block   bool              `json:"block"`
	Devs    []string          `json:"devs"`
	Headers map[string]string `json:"headers"`
	Sources []Source          `json:"sources"`
}

func load() *Conf {
	c := &Conf{Core: "xray", Select: "auto"}
	if b, err := os.ReadFile(dir + "/conf.json"); err == nil {
		json.Unmarshal(b, c)
	}
	if c.Headers == nil {
		c.Headers = map[string]string{}
	}
	return c
}

func write(p string, b []byte) error {
	if err := os.WriteFile(p+".new", b, 0600); err != nil {
		return err
	}
	return os.Rename(p+".new", p)
}

func (c *Conf) save() {
	b, _ := json.MarshalIndent(c, "", " ")
	os.MkdirAll(dir, 0700)
	if err := write(dir+"/conf.json", b); err != nil {
		fail("Не удалось сохранить настройки")
	}
}

func out(v any) { b, _ := json.Marshal(v); fmt.Println(string(b)) }
func fail(s string) {
	out(M{"err": s})
	os.Exit(1)
}

func isSub(u string) bool { return strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://") }

func servers(c *Conf) []Server {
	var all [][]group
	for _, s := range c.Sources {
		if s.Off {
			continue
		}
		b := []byte(s.URL)
		if isSub(s.URL) {
			b, _ = os.ReadFile(dir + "/cache/" + s.ID)
		}
		if g, err := parse(b); err == nil {
			all = append(all, g)
		}
	}
	return collect(all)
}

func client(proxy bool, t time.Duration) *http.Client {
	tr := &http.Transport{Proxy: nil, DisableKeepAlives: true}
	if proxy {
		u, _ := url.Parse(fmt.Sprintf("socks5h://127.0.0.1:%d", socksPort))
		tr.Proxy = http.ProxyURL(u)
	}
	return &http.Client{Transport: tr, Timeout: t}
}

func fetch(c *Conf, s Source, proxy bool, t time.Duration) ([]byte, error) {
	r, err := http.NewRequest("GET", s.URL, nil)
	if err != nil {
		return nil, err
	}
	r.Header.Set("User-Agent", or(or(s.Headers["ua"], c.Headers["ua"]), "Happ/4.13.0"))
	for k, h := range map[string]string{"hwid": "X-HWID", "os": "X-Device-OS", "ver": "X-Ver-OS", "model": "X-Device-model", "locale": "X-Device-Locale"} {
		if v := or(s.Headers[k], c.Headers[k]); v != "" {
			r.Header.Set(h, v)
		}
	}
	res, err := client(proxy, t).Do(r)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, errStatus(res.StatusCode)
	}
	return io.ReadAll(io.LimitReader(res.Body, 4<<20))
}

func newID() string { b := make([]byte, 4); rand.Read(b); return hex.EncodeToString(b) }

var errNoVPN = errors.New("VPN не работает")

type errStatus int

func (e errStatus) Error() string {
	return fmt.Sprintf("сайт ответил ошибкой %d", int(e))
}

func vpnUp() bool {
	k, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", socksPort), 3*time.Second)
	if err == nil {
		k.Close()
	}
	return err == nil
}

var errNoServers = errors.New("Скачивать через VPN пока не через что: сначала добавьте сервер или другую подписку без этой галочки")

// download — подписка с галочкой «только через VPN» напрямую не запрашивается никогда
func download(c *Conf, s Source) ([]byte, error) {
	if s.Via {
		if !vpnUp() {
			return nil, errNoVPN
		}
		return fetch(c, s, true, 120*time.Second)
	}
	b, err := fetch(c, s, false, 40*time.Second)
	if err != nil {
		if !vpnUp() { // скачается, когда VPN включат
			return nil, fmt.Errorf("%w: %w", errNoVPN, err)
		}
		b, err = fetch(c, s, true, 120*time.Second)
	}
	return b, err
}

// update — скачать подписки; не скачалась — остаётся прошлая копия
func update() {
	c := load()
	os.MkdirAll(dir+"/cache", 0700)
	res := map[string]Source{}
	for _, s := range c.Sources {
		if !isSub(s.URL) || s.Off {
			continue
		}
		b, err := download(c, s)
		s.Time, s.Why = time.Now().Unix(), ""
		if err != nil && err != errNoVPN {
			s.Why = why(err)
		}
		if errors.Is(err, errNoVPN) {
			s.Status = "novpn"
		} else if err != nil {
			s.Status = "fail"
		} else if g, e := parse(b); e != nil || len(collect([][]group{g})) == 0 {
			s.Status = "empty"
		} else {
			s.Status, s.Count = "ok", len(collect([][]group{g}))
			write(dir+"/cache/"+s.ID, b)
		}
		res[s.ID] = s
	}
	c = load() // за время скачивания настройки могли измениться
	for i, s := range c.Sources {
		if n, ok := res[s.ID]; ok && n.URL == s.URL {
			c.Sources[i].Status, c.Sources[i].Count, c.Sources[i].Time, c.Sources[i].Why = n.Status, n.Count, n.Time, n.Why
		}
	}
	c.save()
}

func build(path string) {
	c := load()
	sv := servers(c)
	if len(sv) == 0 {
		fmt.Fprintln(os.Stderr, "нет серверов")
		os.Exit(1)
	}
	var cfg M
	if c.Core == "sing-box" {
		if cfg, _ = singConfig(sv, c); cfg == nil {
			fmt.Fprintln(os.Stderr, "sing-box не поддерживает эти серверы, выберите xray")
			os.Exit(1)
		}
	} else {
		cfg = xrayConfig(sv, c)
	}
	b, _ := json.MarshalIndent(cfg, "", " ")
	if err := write(path, b); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func getJSON(u string) M {
	r, err := client(false, 3*time.Second).Get(u)
	if err != nil {
		return nil
	}
	defer r.Body.Close()
	var m M
	json.NewDecoder(r.Body).Decode(&m)
	return m
}

// delays — задержки серверов: ≥0 мс, -1 не отвечает; нет записи — ещё не проверен
func delays(core string) map[string]int {
	res := map[string]int{}
	base := fmt.Sprintf("http://127.0.0.1:%d", statPort)
	if core == "sing-box" {
		for t, p := range obj(getJSON(base + "/proxies")["proxies"]) {
			if h := list(obj(p)["history"]); len(h) > 0 {
				if d := num(obj(h[len(h)-1])["delay"]); d > 0 {
					res[t] = d
				} else {
					res[t] = -1
				}
			}
		}
		return res
	}
	for t, p := range obj(getJSON(base + "/debug/vars")["observatory"]) {
		if a, _ := obj(p)["alive"].(bool); a {
			res[t] = num(obj(p)["delay"])
		} else {
			res[t] = -1
		}
	}
	return res
}

// dead — проверены все серверы, и не ответил ни один. Обычно это значит, что во время проверки не было интернета.
func dead(d map[string]int, n int) bool {
	for _, v := range d {
		if v >= 0 {
			return false
		}
	}
	return n > 0 && len(d) >= n
}

// Проверка при выключенном VPN: vpn.sh ненадолго запускает ядро без правил и сохраняет итог.
type checkResult struct {
	Time int64          `json:"time"`
	D    map[string]int `json:"d"`
}

func lastCheck(b []byte, now int64) (map[string]int, int) {
	var r checkResult
	if json.Unmarshal(b, &r) != nil || r.D == nil || now < r.Time {
		return map[string]int{}, -1
	}
	return r.D, int(now-r.Time) / 60
}

// mask — источник без ключей: их страница никогда не показывает
func mask(s Source) M {
	r := M{"id": s.ID, "status": s.Status, "count": s.Count, "time": s.Time, "sub": isSub(s.URL), "via": s.Via, "off": s.Off, "why": s.Why}
	if isSub(s.URL) {
		u, _ := url.Parse(s.URL)
		if u != nil {
			r["name"], r["host"], r["title"] = or(s.Name, u.Host), u.Host, s.Name
		}
		if len(s.Headers) > 0 {
			h := M{"hwid": s.Headers["hwid"] != ""}
			for _, k := range []string{"ua", "os", "ver", "model", "locale"} {
				h[k] = s.Headers[k]
			}
			r["headers"] = h
		}
	} else if o, n, err := link(s.URL); err == nil {
		r["name"], r["proto"] = n, o["protocol"]
	}
	return r
}

func state() {
	c := load()
	sv := servers(c)
	rd := func(n string) string { b, _ := os.ReadFile(run + "/" + n); return strings.TrimSpace(string(b)) }
	st := rd("state")
	d := map[string]int{}
	checking, ago := st == "off" && rd("checking") != "", -1
	if st == "vpn" || st == "direct" || checking {
		d = delays(c.Core)
	} else if b, err := os.ReadFile(run + "/delays"); err == nil && st == "off" {
		d, ago = lastCheck(b, time.Now().Unix())
	}
	srv, src := []any{}, []any{}
	for _, s := range sv {
		m := M{"tag": s.Tag, "proto": s.Proto, "wl": s.WL, "ok": c.Core != "sing-box" || toSing(s) != nil}
		if v, ok := d[s.Tag]; ok {
			m["delay"] = v
		}
		srv = append(srv, m)
	}
	for _, s := range c.Sources {
		src = append(src, mask(s))
	}
	cores := M{}
	for _, n := range []string{"xray", "sing-box"} {
		cores[n] = findCore(n) != ""
	}
	devs := c.Devs
	if devs == nil {
		devs = []string{}
	}
	h := M{}
	for _, k := range []string{"ua", "os", "ver", "model", "locale"} {
		h[k] = c.Headers[k]
	}
	h["hwid"] = c.Headers["hwid"] != ""
	out(M{"on": c.On, "core": c.Core, "select": c.Select, "only_wl": c.OnlyWL, "block": c.Block, "devs": devs, "headers": h,
		"sources": src, "servers": srv, "cores": cores, "state": st, "error": rd("error"), "updating": rd("updating") != "", "checking": checking, "ago": ago})
}

func findCore(n string) string {
	l, _ := filepath.Glob("/mnt/usb/*/b315/" + n)
	for _, p := range append([]string{"/online/b315/" + n}, l...) {
		if s, err := os.Stat(p); err == nil && s.Mode().IsRegular() {
			return p
		}
	}
	return ""
}

var macRe = regexp.MustCompile(`^([0-9A-F]{2}:){5}[0-9A-F]{2}$`)

var errHeader = errors.New("Данные HWID: только латиница, до 200 символов")

func badHeader(v string) bool {
	return len(v) > 200 || strings.IndexFunc(v, func(r rune) bool { return r < 32 || r > 126 }) >= 0
}

func (c *Conf) enabled() bool {
	for _, s := range c.Sources {
		if !s.Off {
			return true
		}
	}
	return false
}

// ownHeaders — свои данные HWID одной подписки; пустой HWID = оставить прежний
func ownHeaders(f url.Values, old map[string]string) (map[string]string, error) {
	h := map[string]string{}
	if f.Get("own") != "1" {
		return h, nil
	}
	for _, k := range []string{"ua", "hwid", "os", "ver", "model", "locale"} {
		v := strings.TrimSpace(f.Get("h_" + k))
		if k == "hwid" && v == "" {
			v = old[k]
		}
		if badHeader(v) {
			return nil, errHeader
		}
		if v != "" {
			h[k] = v
		}
	}
	return h, nil
}

func subName(f url.Values) (string, error) {
	n := []rune(strings.TrimSpace(strings.Map(func(r rune) rune {
		if r < 32 || r == 127 {
			return -1
		}
		return r
	}, f.Get("name"))))
	if len(n) > 40 {
		return "", errors.New("Название: до 40 символов")
	}
	return string(n), nil
}

// edit — настройки одной подписки; true, если её надо скачать заново
func (c *Conf) edit(f url.Values) (bool, error) {
	var s *Source
	for i := range c.Sources {
		if c.Sources[i].ID == f.Get("id") && isSub(c.Sources[i].URL) {
			s = &c.Sources[i]
		}
	}
	if s == nil {
		return false, errors.New("Подписка не найдена")
	}
	old := *s
	n, err := subName(f)
	if err != nil {
		return false, err
	}
	s.Name = n
	if l := strings.TrimSpace(f.Get("url")); l != "" && l != s.URL {
		if u, err := url.Parse(l); err != nil || !isSub(l) || u.Host == "" || len(strings.Fields(l)) != 1 {
			return false, errors.New("Нужна ссылка на подписку: https://…")
		}
		for _, o := range c.Sources {
			if o.URL == l {
				return false, errors.New("Такая подписка уже добавлена")
			}
		}
		s.URL = l
	}
	s.Via, s.Off = f.Get("via") == "1", f.Get("off") == "1"
	h, err := ownHeaders(f, old.Headers)
	if err != nil {
		return false, err
	}
	s.Headers = h
	if c.On && !c.enabled() {
		return false, errors.New("Больше включённых подписок и ссылок нет. Сначала выключите VPN")
	}
	if s.Via && !old.Via && !s.Off && len(servers(c)) == 0 {
		return false, errNoServers
	}
	same := s.URL == old.URL && s.Via == old.Via && len(h) == len(old.Headers)
	for k := range h {
		same = same && h[k] == old.Headers[k]
	}
	if same && s.Off == old.Off {
		return false, nil
	}
	if s.URL != old.URL {
		s.Status, s.Count = "", 0 // прошлые серверы работают, пока не скачаются новые
	}
	return !s.Off, nil
}

func editSource(f url.Values) {
	c := load()
	again, err := c.edit(f)
	if err != nil {
		fail(err.Error())
	}
	c.save()
	out(M{"ok": 1, "fetch": again})
}

func set(f url.Values) {
	c := load()
	b := func(k string, p *bool) {
		if v := f.Get(k); v == "0" || v == "1" {
			*p = v == "1"
		} else if f.Has(k) {
			fail("Неверная настройка")
		}
	}
	b("on", &c.On)
	b("only_wl", &c.OnlyWL)
	b("block", &c.Block)
	if v := f.Get("core"); v == "xray" || v == "sing-box" {
		c.Core = v
	} else if f.Has("core") {
		fail("Неизвестное ядро")
	}
	if f.Has("devs") {
		c.Devs = nil
		for _, m := range strings.FieldsFunc(strings.ToUpper(f.Get("devs")), func(r rune) bool { return r == ',' || r == ' ' }) {
			if !macRe.MatchString(m) || len(c.Devs) >= 64 {
				fail("Неверный список устройств")
			}
			c.Devs = append(c.Devs, m)
		}
	}
	for _, k := range []string{"ua", "hwid", "os", "ver", "model", "locale"} {
		if !f.Has("h_"+k) || k == "hwid" && f.Get("h_hwid") == "" {
			continue // пустой HWID = не менять
		}
		v := strings.TrimSpace(f.Get("h_" + k))
		if badHeader(v) {
			fail(errHeader.Error())
		}
		c.Headers[k] = v
	}
	if f.Has("select") {
		t, _ := target(servers(c), f.Get("select"))
		if t != f.Get("select") {
			fail("Такого сервера нет")
		}
		c.Select = t
	}
	if c.On && !c.enabled() {
		fail("Сначала добавьте или включите подписку либо ссылку на сервер")
	}
	if c.On && f.Get("on") == "1" && findCore(c.Core) == "" {
		fail("Программа " + c.Core + " не найдена. Вставьте флешку с папкой b315")
	}
	c.save()
	out(M{"ok": 1})
}

func addSource(f url.Values) {
	c := load()
	n, via := 0, false
	own, err := ownHeaders(f, nil)
	if err != nil {
		fail(err.Error())
	}
	links := strings.Fields(f.Get("url"))
	if isConf(f.Get("url")) {
		l, err := wgConf(f.Get("url"), f.Get("name"))
		if err != nil {
			fail("Не удалось разобрать: " + err.Error())
		}
		links = []string{l}
	}
	for _, l := range links {
		dup := false
		for _, s := range c.Sources {
			dup = dup || s.URL == l
		}
		if dup {
			continue
		}
		if isSub(l) {
			if u, err := url.Parse(l); err != nil || u.Host == "" {
				fail("Ссылка на подписку повреждена")
			}
		} else if o, _, err := link(l); err != nil {
			fail("Не удалось разобрать: " + err.Error())
		} else if !usable(o) {
			fail("В ссылке нет адреса сервера")
		}
		if len(c.Sources) >= 50 {
			fail("Можно добавить не больше 50 ссылок")
		}
		s := Source{ID: newID(), URL: l, Via: isSub(l) && f.Get("via") == "1"}
		if isSub(l) {
			s.Headers = own
			if s.Name, err = subName(f); err != nil {
				fail(err.Error())
			}
		}
		c.Sources = append(c.Sources, s)
		via = via || isSub(l) && f.Get("via") == "1"
		n++
	}
	if n == 0 {
		fail("Новых ссылок нет")
	}
	if via && len(servers(c)) == 0 {
		fail(errNoServers.Error())
	}
	c.save()
	out(M{"ok": 1, "added": n})
}

func delSource(f url.Values) {
	c := load()
	for i, s := range c.Sources {
		if s.ID == f.Get("id") {
			c.Sources = append(c.Sources[:i], c.Sources[i+1:]...)
			os.Remove(dir + "/cache/" + s.ID)
			if !c.enabled() {
				c.On = false
			}
			c.save()
			out(M{"ok": 1})
			return
		}
	}
	fail("Ссылка не найдена")
}

// direct — прямой путь к адресам вне белых списков (как rf5g-direct-check): код 0 — работает
func direct() {
	ctx, cancel := context.WithTimeout(context.Background(), 9*time.Second)
	defer cancel()
	ok := make(chan bool, 2)
	for _, u := range []string{testURL, "https://cp.cloudflare.com/generate_204"} {
		go func() {
			r, _ := http.NewRequestWithContext(ctx, "GET", u, nil)
			tr := &http.Transport{DialContext: (&net.Dialer{Timeout: 8 * time.Second}).DialContext}
			res, err := (&http.Client{Transport: tr}).Do(r)
			ok <- err == nil && res.StatusCode == 204
		}()
	}
	if <-ok || <-ok {
		return
	}
	os.Exit(1)
}

func main() {
	a := append(os.Args, "", "", "")
	form := func() url.Values {
		b, _ := io.ReadAll(io.LimitReader(os.Stdin, 16384))
		f, err := url.ParseQuery(strings.TrimSpace(string(b)))
		if err != nil {
			fail("Неверный запрос")
		}
		return f
	}
	switch a[1] {
	case "state":
		state()
	case "set":
		set(form())
	case "add":
		addSource(form())
	case "edit":
		editSource(form())
	case "del":
		delSource(form())
	case "update":
		update()
	case "build":
		build(a[2])
	case "direct":
		direct()
	case "core":
		fmt.Println(findCore(load().Core))
	case "ping":
		ping(form())
	case "dead":
		if c := load(); !dead(delays(c.Core), len(servers(c))) {
			os.Exit(1)
		}
	case "checked": // все ли серверы проверены
		if c := load(); len(delays(c.Core)) < len(servers(c)) {
			os.Exit(1)
		}
	case "delays":
		out(checkResult{time.Now().Unix(), delays(load().Core)})
	case "sms":
		smsMain(a[2], form())
	case "modem":
		modemMain(a[2], form())
	case "upgrade":
		upgradeMain(a[2], a[3])
	case "format": // стереть диск целиком
		fatMain(a[2], a[3])
	case "part":
		partMain(os.Args[2:])
	case "at":
		atMain(form())
	case "shell": // настройки для vpn.sh
		c := load()
		i := map[bool]int{true: 1}
		sort.Strings(c.Devs)
		fmt.Printf("ON=%d\nCORE=%s\nONLY_WL=%d\nBLOCK=%d\nDEVS='%s'\n", i[c.On], c.Core, i[c.OnlyWL], i[c.Block], strings.Join(c.Devs, " "))
	default:
		fmt.Fprintln(os.Stderr, "b315ctl state|set|add|edit|del|update|build ФАЙЛ|direct|core|shell|ping")
		os.Exit(2)
	}
}
