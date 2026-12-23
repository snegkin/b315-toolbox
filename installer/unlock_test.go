package main

import (
	"bufio"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestBridge(t *testing.T) {
	for v, ok := range map[string]bool{"21.318.01.00.983": true, "21.329.01.02.983": true, "21.328.01.00.143": true, "21.323.03.02.1096": true,
		"21.313.05.00.00": false, "21.316.01.00.143": false, "21.318.01.00.1185": false, "11.1": false, "": false} {
		if _, err := bridgeFor(v); (err == nil) != ok {
			t.Errorf("%s: %v", v, err)
		}
	}
}

// имитация заводского роутера: вход, загрузка файла, перезагрузка
type fake struct {
	sync.Mutex
	addr, soft, tok string
	in              bool
	got             []string
	reject          bool
	srv             *http.Server
}

func (f *fake) start(t *testing.T) {
	l, err := net.Listen("tcp", or(f.addr, "127.0.0.1:0"))
	if err != nil {
		t.Error(err)
		return
	}
	f.addr, f.in = l.Addr().String(), false
	f.srv = &http.Server{Handler: f}
	go f.srv.Serve(l)
}

func (f *fake) ServeHTTP(w http.ResponseWriter, q *http.Request) {
	f.Lock()
	defer f.Unlock()
	switch q.URL.Path {
	case "/api/webserver/SesTokInfo":
		f.tok = "tok1"
		io.WriteString(w, "<response><SesInfo>SessionID=a</SesInfo><TokInfo>tok1</TokInfo></response>")
	case "/api/user/state-login":
		io.WriteString(w, "<response><State>-1</State><password_type>4</password_type></response>")
	case "/api/user/login":
		b, _ := io.ReadAll(q.Body)
		if q.Header.Get("__RequestVerificationToken") != "tok1" || !strings.Contains(string(b), b64hash("admin"+b64hash("secret")+"tok1")) {
			io.WriteString(w, "<error><code>108006</code></error>")
			return
		}
		f.in, f.tok = true, "tok2"
		w.Header().Set("Set-Cookie", "SessionID=b; path=/")
		w.Header().Set("__RequestVerificationTokenone", "tok2")
		io.WriteString(w, "<response>OK</response>")
	case "/api/device/information":
		io.WriteString(w, "<response><DeviceName>B315s-22</DeviceName><SoftwareVersion>"+f.soft+"</SoftwareVersion></response>")
	case "/api/monitoring/check-notifications":
		n := "60"
		if f.reject {
			n = "70"
		}
		io.WriteString(w, "<response><OnlineUpdateStatus>"+n+"</OnlineUpdateStatus></response>")
	case "/api/filemanager/upload":
		if !f.in || q.Header.Get("Cookie") != "SessionID=b" || q.FormValue("csrf_token") != "csrf:tok2" || !strings.HasPrefix(q.FormValue("cur_path"), "OU:") {
			io.WriteString(w, "<error><code>125002</code></error>")
			return
		}
		h, _, err := q.FormFile("uploadfile")
		if err != nil {
			io.WriteString(w, "fail")
			return
		}
		b, _ := io.ReadAll(h)
		f.got = append(f.got, string(b))
		io.WriteString(w, "<response>OK</response>")
		if !f.reject {
			go func() {
				time.Sleep(30 * time.Millisecond)
				f.srv.Close()
				time.Sleep(150 * time.Millisecond)
				f.Lock()
				f.soft = modVersion
				f.start(nil)
				f.Unlock()
			}()
		}
	}
}

func TestUnlock(t *testing.T) {
	exe, _ := os.Executable()
	dir := filepath.Join(filepath.Dir(exe), "firmware", "sub")
	os.MkdirAll(dir, 0700)
	put := func(name string) firmware {
		p := filepath.Join(dir, name)
		os.WriteFile(p, []byte(name), 0600)
		h, _ := os.Open(p)
		defer h.Close()
		s, _ := fileSum(h)
		return firmware{s, name}
	}
	tick = 20 * time.Millisecond
	a, b, c := bridges["983"], modFirmware, modWeb
	defer func() { bridges["983"], modFirmware, modWeb = a, b, c }()
	bridges["983"], modFirmware, modWeb = put("a.bin"), put("b.bin"), put("c.bin")
	run := func(f *fake, answers string) error {
		f.start(t)
		defer func() { f.Lock(); f.srv.Close(); f.Unlock() }()
		in = bufio.NewReader(strings.NewReader(answers))
		return unlock(f.addr)
	}
	f := &fake{soft: "21.318.01.00.983"}
	if err := run(f, "wrong\nsecret\nДА\n"); err != nil || strings.Join(f.got, ",") != "a.bin,b.bin,c.bin" {
		t.Errorf("полный путь: %v %v", err, f.got)
	}
	f = &fake{soft: modVersion} // прервано после первого шага
	if err := run(f, "secret\nДА\n"); err != nil || strings.Join(f.got, ",") != "b.bin,c.bin" {
		t.Errorf("продолжение: %v %v", err, f.got)
	}
	for name, x := range map[string]struct {
		f   *fake
		ans string
	}{
		"отказ пользователя": {&fake{soft: "21.318.01.00.983"}, "secret\nнет\n"},
		"старая прошивка":    {&fake{soft: "21.313.05.00.00"}, "secret\nДА\n"},
		"неверный пароль":    {&fake{soft: "21.318.01.00.983"}, "1\n2\n3\n4\n"},
	} {
		if err := run(x.f, x.ans); err == nil || len(x.f.got) > 0 {
			t.Errorf("%s: %v %v", name, err, x.f.got)
		}
	}
	f = &fake{soft: "21.318.01.00.983", reject: true}
	if err := run(f, "secret\nДА\n"); err == nil || len(f.got) != 1 {
		t.Errorf("роутер отклонил: %v %v", err, f.got)
	}
	modWeb.sum = "нет"
	f = &fake{soft: "21.318.01.00.983"}
	if err := run(f, "secret\nДА\n"); err == nil || len(f.got) > 0 {
		t.Errorf("нет файла: %v %v", err, f.got)
	}
}
