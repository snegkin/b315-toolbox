package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

var where = new(string)

// wants — место, выбранное галочками в окне или меню; "" = решить самим. nil = выбирали не там, можно спрашивать
var wants map[string]string

// choice — место для части: int (внутренняя память) или имя флешки
type choice struct {
	at   string
	move bool // часть стоит в другом месте, переносим
	err  error
}

type spot struct {
	id   string
	free int64 // КБ
}

func (s spot) name() string {
	if s.id == "int" {
		return T("Внутренняя память")
	}
	return T("Флешка ") + s.id
}

func placed(id string) bool { return id == "entware" || id == "xray" || id == "sing-box" }

func mb(kb int64) string {
	if kb >= 1<<20 {
		s := fmt.Sprintf(T("%.1f ГБ"), float64(kb)/(1<<20))
		if !english {
			s = strings.Replace(s, ".", ",", 1)
		}
		return s
	}
	return fmt.Sprintf(T("%d МБ"), kb>>10)
}

// entwareKB — начальный набор вместе с программами для образа
const entwareKB = 14 << 10

const reserve = 8 << 10 // столько КБ остаётся свободным

// size — сколько КБ займёт часть; для Entware на флешке это файл целиком
func size(p part, at string) (int64, error) {
	if p.id == "entware" {
		if at == "int" {
			return entwareKB, nil
		}
		return 612<<10 - reserve, nil
	}
	f, err := os.Open(filepath.Join(filesDir(), p.file))
	if err != nil {
		return 0, err
	}
	defer f.Close()
	var b [4]byte // длина распакованного файла в конце gzip
	st, err := f.Stat()
	if err != nil {
		return 0, err
	}
	if _, err = f.ReadAt(b[:], st.Size()-4); err != nil {
		return 0, err
	}
	return int64(binary.LittleEndian.Uint32(b[:])) >> 10, nil
}

// parseSpace разбирает ответ шага space: места и где что стоит
func parseSpace(s string) (spots []spot, at map[string]string) {
	at = map[string]string{}
	for _, l := range strings.Split(s, "\n") {
		f := strings.Fields(l)
		switch {
		case len(f) == 2 && f[0] == "INT":
			n, _ := strconv.ParseInt(f[1], 10, 64)
			spots = append([]spot{{"int", n}}, spots...)
		case len(f) == 3 && f[0] == "USB":
			n, _ := strconv.ParseInt(f[2], 10, 64)
			spots = append(spots, spot{f[1], n})
		case len(f) >= 3 && f[0] == "AT":
			at[f[1]] = f[2] // внутренняя память идёт последней и главнее
		}
	}
	return
}

// pick выбирает место: спрашивает, если подходит несколько, иначе решает сама и предупреждает
func pick(name string, need func(at string) int64, spots []spot, cur, want string, ask func(string) string) choice {
	var ok []spot
	var short []string
	for _, s := range spots {
		if want != "" && (want == "int") != (s.id == "int") {
			continue
		}
		if s.id == cur || s.free >= need(s.id)+reserve {
			ok = append(ok, s)
		} else {
			short = append(short, fmt.Sprintf(T("%s: свободно %s, нужно %s"), low(s.name()), mb(s.free), mb(need(s.id)+reserve)))
		}
	}
	if len(ok) == 0 {
		if len(short) == 0 {
			short = []string{T("флешка не найдена, для неё нужна часть «Общий доступ к USB-диску»")}
		} else if len(spots) == 1 {
			short = append(short, T("флешка не найдена"))
		}
		return choice{err: errors.New(T("не хватает места. ") + strings.Join(short, "; "))}
	}
	def := 0
	for i, s := range ok {
		if s.id == cur {
			def = i
		}
	}
	if ask != nil && len(ok) > 1 {
		say("\nКуда поставить %s?\n", name)
		for i, s := range ok {
			note := T(", займёт ") + mb(need(s.id))
			if s.id == cur {
				note = T(", стоит сейчас")
			} else if cur != "" {
				note += T(", будет перенесено")
			}
			say("%d  %s: свободно %s%s\n", i+1, s.name(), mb(s.free), note)
		}
		for {
			a := ask(fmt.Sprintf(T("Выберите (Enter = %d): "), def+1))
			if a == "" || a == "0" {
				break
			}
			if n, err := strconv.Atoi(a); err == nil && n >= 1 && n <= len(ok) {
				def = n - 1
				break
			}
		}
	} else if len(short) > 0 {
		say("%s: ставим сюда: %s, свободно %s. Не подходит %s.\n", name, low(ok[def].name()), mb(ok[def].free), strings.Join(short, "; "))
	}
	return choice{at: ok[def].id, move: cur != "" && cur != ok[def].id}
}

// choose решает, куда поставить Entware и программы VPN
func choose(r *router, todo map[string]bool) map[string]choice {
	plan := map[string]choice{}
	s, err := r.step("space", time.Minute)
	spots, at := parseSpace(s)
	q := ask
	if auto || wants != nil {
		q = nil
	}
	for _, p := range parts {
		if !todo[p.id] || !placed(p.id) {
			continue
		}
		if err != nil {
			plan[p.id] = choice{err: err}
			continue
		}
		if _, e := size(p, "int"); e != nil {
			plan[p.id] = choice{err: e}
			continue
		}
		need := func(a string) int64 { n, _ := size(p, a); return n }
		title, _, _ := strings.Cut(strings.TrimSuffix(strings.TrimPrefix(p.title, "VPN: "), T(" (рекомендуется)")), ":")
		c := pick(title, need, spots, at[p.id], or(wants[p.id], *where), q)
		plan[p.id] = c
		for i := range spots { // следующая часть считает место уже без этой
			if c.err == nil && spots[i].id == c.at && c.at != at[p.id] {
				spots[i].free -= need(c.at)
			}
		}
	}
	out("\n")
	return plan
}
