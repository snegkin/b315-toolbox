package main

import (
	"bufio"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeRouter — telnet, который отвечает как роутер с install.sh; пароль: secret
type fakeRouter struct {
	mu   sync.Mutex
	cmds []string // шаги install.sh
	sums map[string]string
	ver  string
	junk bool          // остатки перепрошивки
	slow time.Duration // сколько роутер думает над каждым шагом
}

var (
	cmdRe  = regexp.MustCompile(`^echo B(\d+)''GN; (.*); echo E\d+''ND$`)
	ncRe   = regexp.MustCompile(`nc -l -p (\d+) > '([^']+)'`)
	stepRe = regexp.MustCompile(`install\.sh (\S+)(.*)$`)
)

func (f *fakeRouter) serve(t *testing.T, addr string) {
	l, err := net.Listen("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	old := telnetPort
	_, telnetPort, _ = net.SplitHostPort(l.Addr().String())
	t.Cleanup(func() { l.Close(); telnetPort = old })
	f.sums = map[string]string{}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go f.talk(c)
		}
	}()
}

func (f *fakeRouter) talk(c net.Conn) {
	defer c.Close()
	b := bufio.NewReader(c)
	fmt.Fprint(c, "login: ")
	b.ReadString('\n')
	fmt.Fprint(c, "Password: ")
	if p, _ := b.ReadString('\n'); p != "secret\n" {
		fmt.Fprint(c, "Login incorrect")
		return
	}
	fmt.Fprint(c, "# ")
	var recv sync.WaitGroup
	for {
		s, err := b.ReadString('\n')
		if err != nil {
			return
		}
		m := cmdRe.FindStringSubmatch(strings.TrimSpace(s))
		if m == nil {
			continue
		}
		out := f.answer(m[2], &recv)
		fmt.Fprintf(c, "B%sGN\n%s\nE%sND\n", m[1], out, m[1])
	}
}

func (f *fakeRouter) answer(x string, recv *sync.WaitGroup) string {
	if n := ncRe.FindStringSubmatch(x); n != nil && !strings.Contains(x, "pgrep") {
		l, err := net.Listen("tcp", "127.0.0.1:"+n[1])
		if err != nil {
			return ""
		}
		recv.Add(1)
		go func() {
			defer recv.Done()
			defer l.Close()
			if q, err := l.Accept(); err == nil {
				s, _ := fileSum(q)
				q.Close()
				f.mu.Lock()
				f.sums[n[2]] = s
				f.mu.Unlock()
			}
		}()
		return ""
	}
	recv.Wait()
	if m := stepRe.FindStringSubmatch(x); m != nil && m[1] != "check" && m[1] != "place" {
		time.Sleep(f.slow)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if strings.Contains(x, "sha256sum") {
		return f.sums[strings.Split(x, "'")[1]]
	}
	m := stepRe.FindStringSubmatch(x)
	if m == nil {
		return ""
	}
	f.cmds = append(f.cmds, m[1]+m[2])
	switch m[1] {
	case "check":
		r := "MODEL B315s-22\nFREE 60000 900 900\nVER " + f.ver
		if f.junk {
			r += "\nJUNK 81432"
		}
		if f.ver != "" {
			r += "\nHAVE agh usb\nOBT 1"
		}
		return r + "\nOK"
	case "space":
		if f.ver == "" {
			return "OK"
		}
		return "INT 60000\nUSB sda1 6400000\nAT xray int 30000\nOK"
	case "place":
		return "DIR /online/b315\nOK"
	case "agh":
		return "ERR Не хватило места для AdGuard"
	case "finish":
		return "URL http://192.168.8.1:5080\nOK"
	case "base":
		f.ver = version
	case "junk":
		if !f.junk {
			return "ERR Остатков перепрошивки нет"
		}
		f.junk = false
		return "FILE /online/firmware1.bin\nOK"
	}
	return "OK"
}

// fakeFiles кладёт рядом с тестом маленькие архивы вместо настоящих программ
func fakeFiles(t *testing.T) {
	os.MkdirAll(filesDir(), 0700)
	for _, p := range parts[1:] {
		if p.id == "sing-box" {
			continue // «нет файла»
		}
		h, err := os.Create(filepath.Join(filesDir(), p.file))
		if err != nil {
			t.Fatal(err)
		}
		z := gzip.NewWriter(h)
		z.Write(make([]byte, 5<<20))
		z.Close()
		h.Close()
	}
	t.Cleanup(func() { os.RemoveAll(filesDir()) })
}

// TestFake — роутер понарошку, чтобы посмотреть окно и меню глазами:
// B315_FAKE=127.0.0.1:2323 go test -run Fake . и программа с -ldflags "-X main.telnetPort=2323"
func TestFake(t *testing.T) {
	a := os.Getenv("B315_FAKE")
	if a == "" {
		t.Skip()
	}
	(&fakeRouter{ver: os.Getenv("B315_FAKE_VER"), slow: 3 * time.Second, junk: true}).serve(t, a)
	time.Sleep(time.Minute)
}

func TestGUI(t *testing.T) {
	fakeFiles(t)
	f := &fakeRouter{junk: true}
	f.serve(t, "127.0.0.1:0")
	w := newWindow("127.0.0.1", "")
	s := httptest.NewServer(w)
	defer s.Close()
	w.addr = strings.TrimPrefix(s.URL, "http://")
	win = w
	defer func() { win, wants, pageURL = nil, nil, "" }()

	req := func(m, path, body string, h ...string) (int, string) {
		q, _ := http.NewRequest(m, s.URL+path, strings.NewReader(body))
		for i := 0; i+1 < len(h); i += 2 {
			if h[i] == "Host" {
				q.Host = h[i+1]
			}
			q.Header.Set(h[i], h[i+1])
		}
		r, err := http.DefaultClient.Do(q)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		b, _ := io.ReadAll(r.Body)
		return r.StatusCode, string(b)
	}
	for _, x := range [][]string{{"GET", "/"}, {"GET", "/?t=x"}, {"GET", "/api/state"}, {"POST", "/api/remove", "X-Token", "x"},
		{"GET", "/?t=" + w.token, "Host", "evil.example"}, {"GET", "/show"}, {"POST", "/show"}} {
		if c, _ := req(x[0], x[1], "{}", x[2:]...); c != 403 {
			t.Errorf("%v: %d", x, c)
		}
	}
	if c, b := req("GET", "/?t="+w.token, ""); c != 200 || !strings.Contains(b, "loop()") || strings.Contains(b, "ZgotmplZ") {
		t.Errorf("страница: %d", c)
	}
	post := func(path, body string) int {
		c, _ := req("POST", path, body, "X-Token", w.token)
		return c
	}
	// wait — как страница: ждёт новостей, пока не выполнится условие
	n := -1
	wait := func(what string, ok func(state) bool) (x state) {
		for end := time.Now().Add(20 * time.Second); time.Now().Before(end); {
			_, b := req("GET", fmt.Sprintf("/api/state?n=%d", n), "", "X-Token", w.token)
			x = state{}
			if err := json.Unmarshal([]byte(b), &x); err != nil {
				t.Fatal(err)
			}
			if n = x.N; ok(x) {
				return
			}
		}
		t.Fatalf("не дождались: %s: %+v", what, x)
		return
	}
	asked := func(x state) bool { return x.Prompt != nil }
	idle := func(x state) bool { return !x.Busy }

	if post("/api/probe", `{"Host":"a b;c"}`) == 200 {
		t.Error("принят неверный адрес")
	}
	post("/api/probe", `{"Host":"127.0.0.1"}`)
	x := wait("пароль", asked)
	if x.Prompt.Kind != "pass" || post("/api/probe", `{"Host":"127.0.0.1"}`) == 200 || post("/api/answer", `{"ID":-5,"Answer":"secret"}`) == 200 {
		t.Error("вопрос о пароле")
	}
	post("/api/answer", fmt.Sprintf(`{"ID":%d,"Answer":"wrong"}`, x.Prompt.ID))
	if x = wait("отказ", idle); x.OK || x.Screen != "connect" || w.pass != "" {
		t.Errorf("неверный пароль: %+v", x)
	}
	post("/api/probe", `{"Host":"127.0.0.1"}`)
	x = wait("пароль", asked)
	post("/api/answer", fmt.Sprintf(`{"ID":%d,"Answer":"secret"}`, x.Prompt.ID))
	x = wait("список", idle)
	if x.Screen != "parts" || len(x.Parts) != len(parts)+1 || x.Parts[6].ID != junk || x.Parts[6].On || x.Parts[6].KB != -81432 || !x.Parts[5].Missing || !x.Parts[1].On || x.Parts[3].On || len(x.Places) != 1 {
		t.Errorf("список: %+v", x)
	}
	f.cmds = nil
	post("/api/install", `{"Parts":["agh","entware","xray","junk"],"Places":{"entware":"usb","xray":"int"}}`)
	x = wait("установка", idle)
	if x.Screen != "done" || x.OK || x.Marks["agh"].State != "bad" || x.Marks["agh"].Why == "" || x.Marks["xray"].State != "ok" || x.Marks["base"].State != "ok" || x.URL != "http://192.168.8.1:5080" {
		t.Errorf("итог: %+v", x)
	}
	if i, j := slices.Index(f.cmds, "junk"), slices.Index(f.cmds, "agh"); i < 0 || i > j || x.Marks[junk].State != "ok" || !strings.Contains(x.Log, "/online/firmware1.bin") {
		t.Error("уборка не до установки:", f.cmds)
	}
	if c := strings.Join(f.cmds, "\n"); !strings.Contains(c, "entware sda1") || !strings.Contains(c, "xray int") || strings.Contains(x.Log, "\r") || strings.Contains(x.Log, " 50%") || x.Pct < 99 || x.Step == "" {
		t.Errorf("шаги:\n%s\n%s", c, x.Log)
	}
	f.cmds = nil
	post("/api/remove", `{"Settings":true}`)
	if x = wait("удаление", idle); !x.OK || !slices.Contains(f.cmds, "remove all") {
		t.Errorf("удаление: %+v %v", x, f.cmds)
	}

	// окно закрыли на вопросе: вопрос отменяется, программа может завершиться
	w.pass = ""
	post("/api/probe", `{"Host":"127.0.0.1"}`)
	wait("пароль", asked)
	if w.away(time.Hour) || w.away(0) {
		t.Error("завершение посреди дела")
	}
	wait("отмена", idle)
	if !w.away(0) {
		t.Error("без окна программа не завершится")
	}
}

func TestForm(t *testing.T) {
	fakeFiles(t)
	items := listParts(map[string]string{"VER": "1.5.1", "HAVE": "agh usb"}, map[string]string{"xray": "sda1"})
	f := newForm(map[string]string{"MODEL": "B315s-22", "VER": "1.5.1"}, items, []spot{{"int", 36000}, {"sda1", 6400000}})
	if !items[0].On || !items[1].On || items[3].On || !items[4].On || !items[5].Missing || f.places[f.want["xray"]] != "sda1" {
		t.Fatalf("%+v %v", items, f.want)
	}
	press := func(l ...string) (a string) {
		for _, k := range l {
			a = f.key(k)
		}
		return
	}
	press("up", "space") // sing-box: файла нет
	if items[5].On {
		t.Error("отмечена часть без файла")
	}
	press("up", "space", "up", "enter", "right", "right", "right", "left") // xray снят, entware на флешку
	if items[4].On || !items[3].On || f.places[f.want["entware"]] != "sda1" {
		t.Errorf("%+v %v", items, f.want)
	}
	if f.tight() {
		t.Error("на флешке места хватает")
	}
	f.free = 100
	press("left") // Entware во внутреннюю память
	if !f.tight() {
		t.Error("нет предупреждения о месте")
	}
	press("up", "up", "up", "space")
	if !items[0].On {
		t.Error("страница управления снята")
	}
	if press("up") != "" || press("enter") != "quit" || press("up", "enter") != "remove" || press("up", "enter") != "install" {
		t.Error("действия")
	}
	esc := regexp.MustCompile("\x1b\\[[0-9;?]*[A-Za-z]|\r")
	for _, w := range []int{30, 80} {
		v := esc.ReplaceAllString(f.view(w), "")
		if strings.Count(v, "\n") > 23 {
			t.Error("меню не влезает в 24 строки")
		}
		for _, l := range strings.Split(v, "\n") {
			if len([]rune(l)) >= w {
				t.Errorf("%d: %q", w, l)
			}
		}
	}
	in = bufio.NewReader(strings.NewReader("\x1b[A"))
	if readKey() != "up" {
		t.Error("стрелка")
	}
	in = bufio.NewReader(strings.NewReader("й"))
	if readKey() != "quit" {
		t.Error("й")
	}
}

func TestAskHost(t *testing.T) {
	f := &fakeRouter{}
	f.serve(t, "127.0.0.1:0")
	in = bufio.NewReader(strings.NewReader("\nплохой адрес\n127.0.0.1\n"))
	if h := askHost("127.0.0.2", false); h != "127.0.0.1" {
		t.Error(h)
	}
	if h, ok := locate("127.0.0.2", true); ok || h != "127.0.0.2" {
		t.Error("названный адрес заменён:", h)
	}
	ip := func(s string) net.Addr { i, n, _ := net.ParseCIDR(s); n.IP = i; return n }
	if l := gateways([]net.Addr{ip("127.0.0.1/8"), ip("192.168.1.100/24"), ip("192.168.1.7/24"), ip("10.0.3.15/24"), ip("8.8.8.8/24"), ip("fe80::1/64")}); strings.Join(l, " ") != "192.168.1.1 10.0.3.1" {
		t.Error(l)
	}
	for body, want := range map[string]bool{"<response><SesInfo>a</SesInfo><TokInfo>b</TokInfo></response>": true, "<html>": false} {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, body) }))
		if huawei(strings.TrimPrefix(s.URL, "http://")) != want {
			t.Error(body)
		}
		s.Close()
	}
}

func TestMeter(t *testing.T) {
	defer func() { job = meter{pct: -1} }()
	job.plan(2, 100)
	var got []int
	see := func() { got = append(got, job.pct) }
	job.next("a", 80)
	job.stage("x", 0, 50, true)
	job.tick(0.5)
	see()
	job.tick(0.1) // повтор передачи не откатывает проценты
	see()
	job.stage("y", 50, 100, true)
	see()
	job.next("b", 20)
	see()
	job.finish("z")
	see()
	if fmt.Sprint(got) != "[20 20 40 80 99]" {
		t.Error(got)
	}
}
