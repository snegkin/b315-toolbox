package main

// Меню с галочками в терминале. Без библиотек: режим клавиатуры переключает stty,
// нет его (Windows) или это не терминал: остаются обычные вопросы.

import (
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
)

func stty(args ...string) (string, error) {
	c := exec.Command("stty", args...)
	c.Stdin = os.Stdin
	b, err := c.Output()
	return strings.TrimSpace(string(b)), err
}

// hideInput прячет пароль при вводе; возвращает функцию, которая всё возвращает
func hideInput() func() {
	old, err := stty("-g")
	if err != nil {
		return func() {}
	}
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	done := make(chan struct{})
	go func() {
		select {
		case <-stop:
			stty(old)
			fmt.Println()
			os.Exit(130)
		case <-done:
		}
	}()
	stty("-echo")
	return func() {
		signal.Stop(stop)
		close(done)
		stty(old)
		fmt.Println()
	}
}

type form struct {
	head   string
	items  []item
	places []string // "" = само, затем int и флешки
	names  []string
	want   map[string]int
	free   int64 // КБ во внутренней памяти
	cur    int
}

var actions = []struct{ id, title string }{
	{"install", T("Установить выбранное")},
	{"remove", T("Удалить всё и вернуть заводские файлы")},
	{"quit", T("Выход")},
}

func newForm(v map[string]string, items []item, spots []spot) *form {
	f := &form{items: items, places: []string{""}, names: []string{T("само")}, want: map[string]int{}}
	f.head = fmt.Sprintf(T("Роутер: %s. Установлено: %s"), v["MODEL"], or(v["VER"], T("ничего"))) + "\n" + T("Свободно: ") + freeText(spots)
	for _, s := range spots {
		if s.id == "int" {
			f.free = s.free
		}
		f.places, f.names = append(f.places, s.id), append(f.names, low(s.name()))
	}
	if len(spots) < 2 { // флешку ещё не видно, но выбрать её можно
		f.places, f.names = []string{"", "int", "usb"}, []string{T("само"), T("внутренняя память"), T("флешка")}
	}
	for _, x := range items {
		for i, p := range f.places {
			if x.At != "" && p == x.At || x.At == "" && *where != "" && (p == *where || *where == "usb" && p != "" && p != "int") {
				f.want[x.ID] = i
			}
		}
	}
	f.cur = len(items) // сразу на «Установить»
	return f
}

// tight — выбранное не помещается во внутреннюю память
func (f *form) tight() bool {
	n := int64(reserve)
	for _, x := range f.items {
		if p := f.places[f.want[x.ID]]; x.On && !x.Have && (p == "" || p == "int") {
			n += x.KB
		}
	}
	return f.free > 0 && n > f.free
}

// key — нажатие; непустой ответ закрывает меню
func (f *form) key(k string) string {
	n := len(f.items) + len(actions)
	switch k {
	case "up":
		f.cur = (f.cur + n - 1) % n
	case "down":
		f.cur = (f.cur + 1) % n
	case "quit":
		return "quit"
	}
	if f.cur >= len(f.items) {
		if k == "enter" {
			return actions[f.cur-len(f.items)].id
		}
		return ""
	}
	x := &f.items[f.cur]
	switch k {
	case "space", "enter":
		x.On = x.ID == "base" || !x.On && !x.Missing
	case "left", "right":
		if x.Placed && !x.Missing {
			d := 1
			if k == "left" {
				d = len(f.places) - 1
			}
			f.want[x.ID] = (f.want[x.ID] + d) % len(f.places)
		}
	}
	return ""
}

func (f *form) view(width int) string {
	var b strings.Builder
	line := func(style, s string) {
		if r := []rune(s); len(r) >= width {
			s = string(r[:max(width-2, 0)]) + "…"
		}
		if style != "" {
			s = "\x1b[" + style + "m" + s + "\x1b[0m"
		}
		b.WriteString(s + "\x1b[K\r\n")
	}
	line("1", "B315 Toolbox "+version)
	for _, l := range strings.Split(f.head, "\n") {
		line("2", l)
	}
	line("", "")
	for i, x := range f.items {
		box, style, mark := "[ ]", "", "  "
		if x.On {
			box = "[x]"
		}
		if x.Missing {
			style = "2"
		}
		if i == f.cur {
			style, mark = "7", "> "
		}
		line(style, mark+box+" "+x.Title)
		var d []string
		switch {
		case x.Missing:
			d = append(d, T("нет файла в папке files"))
		case x.Have:
			d = append(d, T("уже стоит, будет обновлено"))
		case x.ID == "base":
			d = append(d, T("нужна всегда"))
		}
		if x.Size != "" {
			d = append(d, x.Size)
		}
		if x.Placed && !x.Missing {
			d = append(d, T("место: ")+"< "+f.names[f.want[x.ID]]+" >")
		}
		line("2", "      "+strings.Join(d, ", "))
	}
	line("", "")
	for i, a := range actions {
		style, mark := "", "  "
		if i+len(f.items) == f.cur {
			style, mark = "7", "> "
		}
		line(style, mark+a.title)
	}
	if f.tight() {
		line("31", T("Выбранное может не поместиться во внутреннюю память роутера."))
	} else {
		line("", "")
	}
	line("2", T("↑↓ выбор, пробел: галочка, ←→ место, Enter: выполнить, q: выход"))
	return b.String()
}

func readKey() string {
	c, _, err := in.ReadRune()
	if err != nil {
		return "quit"
	}
	switch c {
	case 3, 4, 'q', 'Q', 0x439, 0x419: // Ctrl+C, Ctrl+D, q и та же клавиша в русской раскладке
		return "quit"
	case ' ':
		return "space"
	case '\r', '\n':
		return "enter"
	case 'k':
		return "up"
	case 'j', '\t':
		return "down"
	case 27:
		if in.Buffered() == 0 {
			return "quit"
		}
		in.ReadByte() // [ или O
		for in.Buffered() > 0 {
			x, _ := in.ReadByte()
			if x >= '@' && x <= '~' {
				return map[byte]string{'A': "up", 'B': "down", 'C': "right", 'D': "left"}[x]
			}
		}
	}
	return ""
}

// runTUI показывает меню и заполняет todo; ok = false, если терминал для него не годится
func runTUI(r *router, v map[string]string, todo map[string]bool) (act string, ok bool) {
	if st, err := os.Stdout.Stat(); err != nil || st.Mode()&os.ModeCharDevice == 0 || os.Getenv("TERM") == "" || os.Getenv("TERM") == "dumb" {
		return "", false
	}
	old, err := stty("-g")
	if err != nil {
		return "", false
	}
	items, spots := survey(r, v)
	f := newForm(v, items, spots)
	if _, err = stty("-echo", "-icanon", "-isig", "min", "1", "time", "0"); err != nil {
		return "", false
	}
	fmt.Print("\x1b[?1049h\x1b[?25l") // отдельный экран, курсор спрятан
	for act == "" {
		w, h := 80, 0
		if s, err := stty("size"); err == nil {
			fmt.Sscan(s, &h, &w)
		}
		if w < 20 {
			w = 80
		}
		fmt.Print("\x1b[H" + strings.TrimSuffix(f.view(w), "\r\n") + "\x1b[J")
		act = f.key(readKey())
	}
	fmt.Print("\x1b[?25h\x1b[?1049l")
	stty(old)
	wants = map[string]string{}
	for _, x := range f.items {
		if x.On {
			todo[x.ID] = true
			wants[x.ID] = f.places[f.want[x.ID]]
		}
	}
	return act, true
}
