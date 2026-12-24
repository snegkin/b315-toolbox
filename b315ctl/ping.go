package main

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Проверка связи: время ответа сайтов напрямую и, если VPN запущен, через него.
// ICMP не годится: операторы его режут, а при белых списках соединение открывается, но данные не идут.
// Поэтому сайт считается доступным, только если ответил по https.

var pingHosts = []string{"ya.ru", "www.google.com", "www.youtube.com", "api.telegram.org"}
var portalURL = "http://ya.ru/"
var hostRe = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z][a-z0-9-]*[a-z0-9]$`)

func noRedirect(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

// probe — время одного обмена с сайтом, мс: напрямую это открытие соединения, через VPN — начало https
func probe(u string, proxy bool, wait time.Duration) (int, error) {
	c := client(proxy, wait)
	c.CheckRedirect = noRedirect
	var mu sync.Mutex
	var t0 time.Time
	ms := 0
	start := func() { mu.Lock(); t0 = time.Now(); mu.Unlock() }
	stop := func(err error) {
		mu.Lock()
		if err == nil && ms == 0 {
			ms = max(1, int(time.Since(t0).Milliseconds()))
		}
		mu.Unlock()
	}
	tr := &httptrace.ClientTrace{}
	if proxy {
		tr.TLSHandshakeStart = start
		tr.TLSHandshakeDone = func(_ tls.ConnectionState, err error) { stop(err) }
	} else {
		tr.ConnectStart = func(_, _ string) { start() }
		tr.ConnectDone = func(_, _ string, err error) { stop(err) }
	}
	r, err := http.NewRequestWithContext(httptrace.WithClientTrace(context.Background(), tr), "HEAD", u, nil)
	if err != nil {
		return 0, err
	}
	res, err := c.Do(r)
	if err != nil {
		return 0, err
	}
	res.Body.Close()
	mu.Lock()
	defer mu.Unlock()
	return ms, nil
}

func why(err error) string {
	var st errStatus
	if errors.As(err, &st) {
		return st.Error()
	}
	var d *net.DNSError
	var ce *tls.CertificateVerificationError
	var ne net.Error
	switch {
	case errors.As(err, &d):
		return "адрес не найден"
	case errors.As(err, &ce):
		return "чужой сертификат"
	case errors.As(err, &ne) && ne.Timeout():
		return "не отвечает"
	}
	return "соединение закрыто"
}

// portal — сайт оператора, если он подменяет ответы (кончились деньги, SIM-карта заблокирована)
func portal() string {
	c := client(false, 8*time.Second)
	c.CheckRedirect = noRedirect
	res, err := c.Get(portalURL)
	if err != nil {
		return ""
	}
	res.Body.Close()
	from, _ := url.Parse(portalURL)
	to, err := res.Location()
	if err != nil || to.Hostname() == from.Hostname() || strings.HasSuffix("."+to.Hostname(), ".ya.ru") || strings.HasSuffix("."+to.Hostname(), ".yandex.ru") {
		return ""
	}
	if to.Scheme != "http" && to.Scheme != "https" {
		return ""
	}
	return to.Scheme + "://" + to.Host + "/"
}

func ping(f url.Values) {
	hosts := append([]string{}, pingHosts...)
	if h := strings.ToLower(strings.TrimSpace(f.Get("host"))); h != "" {
		if u, err := url.Parse(h); err == nil && u.Host != "" {
			h = u.Hostname()
		}
		if len(h) > 253 || !hostRe.MatchString(h) {
			fail("Адрес сайта вида example.com")
		}
		hosts = append(hosts, h)
	}
	b, _ := os.ReadFile(run + "/state")
	st := strings.TrimSpace(string(b))
	vpn := st == "vpn" || st == "direct"
	res := make([]M, len(hosts))
	var wg sync.WaitGroup
	var mu sync.Mutex
	for i, h := range hosts {
		res[i] = M{"host": h}
		for _, p := range []bool{false, true} {
			if p && !vpn {
				continue
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				ms, err := probe(fmt.Sprintf("https://%s/", h), p, 10*time.Second)
				k := map[bool]string{false: "direct", true: "vpn"}[p]
				mu.Lock()
				if err != nil {
					res[i][k+"_err"] = why(err)
				} else {
					res[i][k] = ms
				}
				mu.Unlock()
			}()
		}
	}
	var pt string
	wg.Add(1)
	go func() { defer wg.Done(); pt = portal() }()
	wg.Wait()
	out(M{"list": res, "vpn": vpn, "portal": pt})
}
