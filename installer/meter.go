package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// meter — что программа делает сейчас и сколько сделано всего. Доля части зависит от размера её файла:
// время уходит в основном на передачу и распаковку.
type meter struct {
	total, done, weight int64 // вес всех частей, законченных и текущей
	from, to            int   // какие проценты текущей части занимает этот шаг
	n, of               int
	title               string
	pct                 int // -1: сколько всего работы, неизвестно
}

var job = meter{pct: -1}

func (m *meter) plan(of int, total int64) { *m = meter{total: max(total, 1), of: of} }

// next — началась следующая часть, прошлая закончена
func (m *meter) next(title string, weight int64) {
	m.done += m.weight
	m.n, m.title, m.weight, m.from, m.to = m.n+1, title, weight, 0, 0
	m.tick(0)
	out(fmt.Sprintf(T("%d из %d, всего %d%%: %s"), m.n, m.of, m.pct, title) + "\n")
}

// stage — новый шаг: в окне строка над полосой, в журнале и консоли отдельная строка (quiet: её напишет передача файла)
func (m *meter) stage(text string, from, to int, quiet bool) {
	m.from, m.to = from, to
	if !quiet {
		if win != nil {
			out("  " + text + "…\n")
		} else {
			startClock("  " + text + "…")
		}
	}
	if m.of > 0 {
		m.tick(0)
		if m.title != "" {
			text = fmt.Sprintf(T("%d из %d. %s: %s"), m.n, m.of, short(m.title), text)
		}
	}
	if win != nil {
		win.set(func(s *state) { s.Step, s.Pct = text, m.pct })
	}
}

// tick — готова доля f (0–1) текущего шага
func (m *meter) tick(f float64) {
	if m.of == 0 {
		return
	}
	part := float64(m.from) + f*float64(m.to-m.from)
	p := int((float64(m.done)*100 + float64(m.weight)*part) / float64(m.total))
	if p = min(p, 100); p <= m.pct { // назад не идём
		return
	}
	m.pct = p
	if win != nil {
		win.set(func(s *state) { s.Pct = p })
	}
}

// finish — все части пройдены
func (m *meter) finish(text string) {
	m.done, m.weight, m.title = (m.total*99+99)/100, 0, "" // вверх, иначе выйдет 98
	m.stage(text, 0, 0, false)
}

// clock — секунды рядом с долгим шагом в консоли, чтобы было видно, что программа не зависла
var clock struct {
	sync.Mutex
	stop chan struct{}
}

func startClock(text string) {
	stopClock()
	clock.Lock()
	defer clock.Unlock()
	fmt.Print(text)
	stop := make(chan struct{})
	clock.stop = stop
	if st, err := os.Stdout.Stat(); err != nil || st.Mode()&os.ModeCharDevice == 0 {
		return
	}
	go func() {
		for n := 1; ; n++ {
			select {
			case <-stop:
				return
			case <-time.After(time.Second):
			}
			clock.Lock()
			if clock.stop == stop {
				fmt.Print("\r" + text + " " + fmt.Sprintf(T("%d с"), n))
			}
			clock.Unlock()
		}
	}()
}

// stopClock заканчивает строку с секундами; вызывать перед любым выводом в консоль
func stopClock() {
	clock.Lock()
	defer clock.Unlock()
	if clock.stop != nil {
		close(clock.stop)
		clock.stop = nil
		fmt.Println()
	}
}

const junkWeight = 1024

// weight — вес части в КБ: файл плюс постоянная работа на роутере
func weight(p part) int64 {
	n := int64(len(base))
	if p.id != "base" {
		n = fileSize(p)
	}
	return n>>10 + 2048
}

func fileSize(p part) int64 {
	st, err := os.Stat(filepath.Join(filesDir(), p.file))
	if err != nil {
		return 0
	}
	return st.Size()
}

// short — название части без пояснений: «Страница управления», «xray»
func short(t string) string {
	t = strings.TrimSuffix(strings.TrimPrefix(t, "VPN: "), T(" (рекомендуется)"))
	t, _, _ = strings.Cut(t, ":")
	return t
}
