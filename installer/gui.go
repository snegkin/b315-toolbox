package main

// Окно установщика: страница на 127.0.0.1, открытая в Edge или Chrome без адресной строки.
// Вся работа та же, что в консоли: say() пишет в журнал окна, ask() показывает вопрос.

import (
	"crypto/rand"
	"crypto/subtle"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"net"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
)

//go:embed gui.html
var guiHTML string

// guiPort — постоянный, чтобы второй запуск показал уже открытое окно
const guiPort = "21315"

var win *window

type exitCode int

type prompt struct {
	ID   int    `json:"id"`
	Text string `json:"text"`
	Kind string `json:"kind"` // text, pass, yes
}

type status struct {
	State string `json:"state"` // run, ok, bad
	Why   string `json:"why"`
}

type place struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Free string `json:"free"`
	KB   int64  `json:"kb"`
}

type state struct {
	N        int               `json:"n"`
	Screen   string            `json:"screen"` // connect, parts, work, done
	Host     string            `json:"host"`
	Busy     bool              `json:"busy"`
	OK       bool              `json:"ok"`
	Op       string            `json:"op"`
	Step     string            `json:"step"` // что делается сейчас
	Pct      int               `json:"pct"`  // готово всего, -1 = неизвестно
	Log      string            `json:"log"`
	Prompt   *prompt           `json:"prompt"`
	Model    string            `json:"model"`
	Ver      string            `json:"ver"`
	Parts    []item            `json:"parts"`
	Places   []place           `json:"places"`
	Marks    map[string]status `json:"marks"`
	URL      string            `json:"url"`
	Unpacked bool              `json:"unpacked"`
}

type window struct {
	mu          sync.Mutex
	s           state
	line        string // последняя, ещё не законченная строка журнала
	changed     chan struct{}
	answer      chan string // nil, если вопроса нет
	pass        string
	token, addr string
	open        int // сколько страниц ждут новостей
	seen        time.Time
	quit        chan struct{}
	once        sync.Once
}

func newWindow(host, pass string) *window {
	b := make([]byte, 16)
	rand.Read(b)
	return &window{s: state{Screen: "connect", Host: host, Unpacked: unpacked()}, pass: pass, token: hex.EncodeToString(b),
		changed: make(chan struct{}), quit: make(chan struct{})}
}

// set меняет состояние и будит страницу
func (w *window) set(f func(*state)) {
	w.mu.Lock()
	defer w.mu.Unlock()
	f(&w.s)
	w.s.N++
	close(w.changed)
	w.changed = make(chan struct{})
}

// print — журнал; \r начинает строку заново, как в консоли
func (w *window) print(t string) {
	w.set(func(s *state) {
		for _, c := range t {
			switch c {
			case '\r':
				w.line = ""
			case '\n':
				s.Log = s.Log[:len(s.Log)-w.tail(s)] + w.line + "\n"
				w.line = ""
				continue
			default:
				w.line += string(c)
				continue
			}
			s.Log = s.Log[:len(s.Log)-w.tail(s)]
		}
		s.Log = s.Log[:len(s.Log)-w.tail(s)] + w.line
	})
}

// tail — длина незаконченной строки в журнале
func (w *window) tail(s *state) int { return len(s.Log) - strings.LastIndex(s.Log, "\n") - 1 }

func (w *window) mark(id, st, why string) {
	w.set(func(s *state) {
		m := map[string]status{id: {st, why}} // новая карта: старую может читать страница
		for k, v := range s.Marks {
			if k != id {
				m[k] = v
			}
		}
		s.Marks = m
	})
}

func (w *window) ask(q, kind string) string {
	c := make(chan string, 1)
	w.set(func(s *state) {
		w.answer = c
		s.Prompt = &prompt{s.N + 1, strings.TrimSpace(q), kind}
	})
	a, ok := <-c
	if !ok { // окно закрыли, отвечать некому
		panic(exitCode(1))
	}
	return strings.TrimSpace(a)
}

// job — одно дело в фоне; finish() внутри него возвращается сюда
func (w *window) job(op, screen string, f func()) bool {
	started := false
	w.set(func(s *state) {
		if s.Busy {
			return
		}
		started = true
		s.Step, s.Pct = "", -1
		w.line = ""
		s.Busy, s.OK, s.Op, s.Screen, s.Log, s.Marks, s.URL = true, false, op, screen, "", nil, ""
	})
	if started {
		go func() {
			ok := true
			defer func() {
				if e := recover(); e != nil {
					c, known := e.(exitCode)
					if ok = known && c == 0; !known {
						say("\nОшибка в программе: %v\n", e)
					}
				}
				w.set(func(s *state) {
					s.Busy, s.OK, s.Prompt, s.URL = false, ok, nil, pageURL
					w.answer = nil
					if screen == "work" {
						s.Screen = "done"
					}
				})
			}()
			f()
		}()
	}
	return started
}

func (w *window) probe(host string, given bool) bool {
	return w.job("probe", "connect", func() {
		w.set(func(s *state) { s.Host = host })
		host, ok := locate(host, given)
		w.set(func(s *state) { s.Host = host })
		if !ok {
			say("Роутер %s не отвечает. Проверьте, что компьютер подключён к нему.\n", host)
			finish(1)
		}
		r, v := prepare(host, &w.pass)
		defer r.c.Close()
		items, spots := survey(r, v)
		r.clean()
		w.set(func(s *state) {
			s.Screen, s.Model, s.Ver, s.Parts, s.Places = "parts", v["MODEL"], v["VER"], items, nil
			for _, x := range spots {
				s.Places = append(s.Places, place{x.id, x.name(), mb(x.free), x.free})
			}
		})
	})
}

func (w *window) host() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.s.Host
}

func (w *window) install(todo map[string]bool, places map[string]string) bool {
	return w.job("install", "work", func() {
		pageURL, wants = "", places
		r, v := prepare(w.host(), &w.pass)
		defer r.c.Close()
		needs(todo, v)
		for _, p := range parts {
			if todo[p.id] {
				mark(p.id, "wait", "")
			}
		}
		if todo[junk] {
			mark(junk, "wait", "")
		}
		install(r, todo)
	})
}

func (w *window) remove(settings bool) bool {
	return w.job("remove", "work", func() {
		pageURL = ""
		r, _ := prepare(w.host(), &w.pass)
		defer r.c.Close()
		remove(r, settings)
	})
}

var hostRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.-]{0,99}$`)
var placeRe = regexp.MustCompile(`^[a-z0-9]{0,16}$`)

func (w *window) ServeHTTP(o http.ResponseWriter, q *http.Request) {
	h := o.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	if q.Host != w.addr { // чужой сайт мог подставить своё имя с адресом 127.0.0.1
		http.Error(o, "host", http.StatusForbidden)
		return
	}
	good := func(t string) bool { return subtle.ConstantTimeCompare([]byte(t), []byte(w.token)) == 1 }
	switch {
	case q.URL.Path == "/show" && q.Method == "POST" && q.Header.Get("X-B315") == "show": // второй запуск; с чужого сайта заголовок не послать
		openWindow(w.url())
		io.WriteString(o, "b315")
		return
	case q.URL.Path == "/" && q.Method == "GET" && good(q.URL.Query().Get("t")):
		h.Set("Content-Type", "text/html; charset=utf-8")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; connect-src 'self'; img-src data:; frame-ancestors 'none'; form-action 'none'; base-uri 'none'")
		guiPage.Execute(o, map[string]any{"En": english, "Version": version})
		return
	case !strings.HasPrefix(q.URL.Path, "/api/") || !good(q.Header.Get("X-Token")):
		http.Error(o, "token", http.StatusForbidden)
		return
	}
	if q.URL.Path == "/api/state" {
		w.state(o, q)
		return
	}
	var a struct {
		Host, Answer string
		ID           int
		Parts        []string
		Places       map[string]string
		Settings     bool
	}
	if q.Method != "POST" || json.NewDecoder(io.LimitReader(q.Body, 1<<16)).Decode(&a) != nil {
		http.Error(o, "bad request", http.StatusBadRequest)
		return
	}
	ok := false
	switch q.URL.Path {
	case "/api/probe":
		ok = hostRe.MatchString(a.Host) && w.probe(a.Host, true)
	case "/api/install":
		todo := map[string]bool{"base": true}
		for _, x := range a.Parts {
			if x == junk {
				todo[x] = true
			}
			for _, p := range parts {
				if p.id == x {
					todo[x] = true
				}
			}
		}
		ok = true
		if a.Places == nil {
			a.Places = map[string]string{}
		}
		for _, x := range a.Places {
			ok = ok && placeRe.MatchString(x)
		}
		ok = ok && w.install(todo, a.Places)
	case "/api/remove":
		ok = w.remove(a.Settings)
	case "/api/answer":
		w.set(func(s *state) {
			if w.answer != nil && s.Prompt != nil && s.Prompt.ID == a.ID {
				w.answer <- a.Answer
				w.answer, s.Prompt, ok = nil, nil, true
			}
		})
	case "/api/quit":
		w.mu.Lock()
		ok = !w.s.Busy
		w.mu.Unlock()
		if ok {
			defer time.AfterFunc(300*time.Millisecond, w.stop)
		}
	}
	if !ok {
		http.Error(o, "busy", http.StatusConflict)
		return
	}
	io.WriteString(o, "{}")
}

func (w *window) stop() { w.once.Do(func() { close(w.quit) }) }

// state отвечает, когда появится что-то новее n; открытое соединение значит, что окно не закрыли
func (w *window) state(o http.ResponseWriter, q *http.Request) {
	w.mu.Lock()
	w.open++
	w.seen = time.Now()
	for q.URL.Query().Get("n") == fmt.Sprint(w.s.N) {
		c := w.changed
		w.mu.Unlock()
		select {
		case <-c:
		case <-q.Context().Done():
		}
		w.mu.Lock()
		if q.Context().Err() != nil {
			break
		}
	}
	w.open--
	w.seen = time.Now()
	s := w.s
	w.mu.Unlock()
	o.Header().Set("Content-Type", "application/json")
	json.NewEncoder(o).Encode(s)
}

// away — окна нет уже d. Начатую установку это не прерывает, а вопрос без окна отменяется.
func (w *window) away(d time.Duration) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.open > 0 || time.Since(w.seen) < d {
		return false
	}
	if w.answer != nil {
		close(w.answer)
		w.answer, w.s.Prompt = nil, nil
		return false
	}
	return !w.s.Busy
}

func (w *window) url() string {
	l := "en"
	if !english {
		l = "ru"
	}
	return "http://" + w.addr + "/?t=" + w.token + "&lang=" + l
}

var guiPage = template.Must(template.New("gui").Funcs(template.FuncMap{"T": T}).Parse(guiHTML))

func runGUI(host, pass string, given bool) error {
	l, err := net.Listen("tcp", "127.0.0.1:"+guiPort)
	if err != nil {
		q, _ := http.NewRequest("POST", "http://127.0.0.1:"+guiPort+"/show", nil)
		q.Header.Set("X-B315", "show")
		if x, e := (&http.Client{Timeout: 5 * time.Second}).Do(q); e == nil {
			b, _ := io.ReadAll(io.LimitReader(x.Body, 16))
			x.Body.Close()
			if string(b) == "b315" {
				return nil // установщик уже запущен, его окно показано
			}
		}
		if l, err = net.Listen("tcp", "127.0.0.1:0"); err != nil {
			return err
		}
	}
	w := newWindow(host, pass)
	w.addr = l.Addr().String()
	srv := &http.Server{Handler: w}
	go srv.Serve(l)
	defer srv.Close()
	if err := openWindow(w.url()); err != nil {
		return err
	}
	say("Установщик открывается в отдельном окне. Если его не видно, откройте в браузере:\n%s\n", w.url())
	again := false
	for start := time.Now(); ; {
		select {
		case <-w.quit:
			return nil
		case <-time.After(300 * time.Millisecond):
		}
		w.mu.Lock()
		first := w.seen.IsZero()
		w.mu.Unlock()
		switch {
		case !first:
			if win == nil { // страница ответила, теперь консоль не нужна
				win = w
				hideConsole()
				w.probe(host, given)
			}
			if w.away(15 * time.Second) {
				return nil
			}
		case !again && time.Since(start) > 20*time.Second: // Edge не показал страницу: пробуем обычный браузер
			again = true
			openBrowser(w.url())
		case time.Since(start) > time.Minute:
			return errors.New(T("браузер не показал страницу"))
		}
	}
}
