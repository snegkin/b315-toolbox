package main

import (
	"io"
	"net"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"
)

// huawei — по адресу отвечает заводская страница, а не чужой роутер
func huawei(host string) bool {
	x, err := (&http.Client{Timeout: 4 * time.Second}).Get("http://" + host + "/api/webserver/SesTokInfo")
	if err != nil {
		return false
	}
	defer x.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(x.Body, 4096))
	return strings.Contains(string(b), "<TokInfo>")
}

func alive(host string) bool {
	c := make(chan bool, 2)
	go func() { c <- telnetOpen(host) }()
	go func() { c <- huawei(host) }()
	return <-c || <-c
}

// gateways — адреса x.x.x.1 в сетях компьютера: там обычно роутер
func gateways(addrs []net.Addr) (l []string) {
	for _, a := range addrs {
		n, ok := a.(*net.IPNet)
		if !ok || n.IP.To4() == nil || !n.IP.IsPrivate() {
			continue
		}
		ip := slices.Clone(n.IP.To4())
		ip[3] = 1
		if s := ip.String(); !slices.Contains(l, s) {
			l = append(l, s)
		}
	}
	return
}

// search — роутер Huawei в сетях компьютера; "" = не нашёлся
func search() string {
	addrs, _ := net.InterfaceAddrs()
	l := gateways(addrs)
	found := make([]chan bool, len(l))
	for i, h := range l {
		found[i] = make(chan bool, 1)
		go func() { found[i] <- huawei(h) }()
	}
	for i, h := range l {
		if <-found[i] {
			return h
		}
	}
	return ""
}

// locate — адрес роутера и отвечает ли он. given: адрес назвал человек, другой не ищем.
func locate(host string, given bool) (string, bool) {
	say("Ищу роутер %s…\n", host)
	if ok := alive(host); ok || given {
		return host, ok
	}
	if h := search(); h != "" {
		say("По адресу %s роутера нет, нашёлся по адресу %s\n", host, h)
		return h, true
	}
	return host, false
}

// askHost — спрашивать адрес, пока роутер не ответит
func askHost(host string, ok bool) string {
	for ; !ok; ok = alive(host) {
		say("Роутер %s не отвечает. Проверьте, что компьютер подключён к нему.\n", host)
		a := ask(T("Адрес роутера (Enter: попробовать ещё раз, 0: выход): "))
		switch {
		case a == "0":
			os.Exit(1)
		case a == "":
		case hostRe.MatchString(a):
			host = a
		default:
			say("Нужен адрес вида 192.168.1.1\n")
		}
	}
	return host
}
