package main

import (
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
)

// item — строка с галочкой в окне и в меню терминала
type item struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Size    string `json:"size"`
	KB      int64  `json:"kb"`      // сколько займёт в памяти роутера
	Have    bool   `json:"have"`    // уже стоит
	Missing bool   `json:"missing"` // нет файла рядом с программой
	Placed  bool   `json:"placed"`  // можно выбрать место
	At      string `json:"at"`      // где стоит сейчас
	On      bool   `json:"on"`
}

// junk — не часть, а уборка: файлы прошивки, оставшиеся в памяти роутера после прошлого обновления
const junk = "junk"

// survey — что стоит на роутере, что можно поставить и сколько где места
func survey(r *router, v map[string]string) ([]item, []spot) {
	job.stage(T("смотрю, что установлено и сколько места"), 0, 0, false)
	s, _ := r.step("space", time.Minute)
	spots, at := parseSpace(s)
	if len(spots) == 0 { // Toolbox ещё не стоит, и считать место на флешке нечем
		n, _, _ := strings.Cut(v["FREE"], " ")
		if kb, err := strconv.ParseInt(n, 10, 64); err == nil {
			spots = []spot{{"int", kb}}
		}
	}
	return listParts(v, at), spots
}

func listParts(v, at map[string]string) []item {
	have := strings.Fields(v["HAVE"])
	var l []item
	for _, p := range parts {
		x := item{ID: p.id, Title: p.title, Placed: placed(p.id), At: at[p.id]}
		if p.id == "base" {
			x.Have, x.On = v["VER"] != "", true
		} else {
			x.Have = x.At != "" || slices.Contains(have, p.id)
			n, err := size(p, "int")
			if x.Missing = err != nil; !x.Missing {
				x.Size, x.KB = mb(n), n
			}
			// на новом роутере отмечено обычное, на настроенном то, что уже стоит
			x.On = !x.Missing && (x.Have || v["VER"] == "" && (p.id == "agh" || p.id == "usb" || p.id == "xray"))
		}
		l = append(l, x)
	}
	if kb, _ := strconv.ParseInt(v["JUNK"], 10, 64); kb > 0 { // удалять чужое решает человек, поэтому не отмечено
		l = append(l, item{ID: junk, Title: T("Удалить остатки перепрошивки"), Size: T("освободит ") + mb(kb), KB: -kb})
	}
	return l
}

// unpacked — лежит ли рядом папка files: программу часто запускают прямо из архива
func unpacked() bool {
	_, err := os.Stat(filesDir())
	return err == nil
}

func freeText(spots []spot) string {
	var l []string
	for _, s := range spots {
		l = append(l, low(s.name())+" "+mb(s.free))
	}
	return strings.Join(l, ", ")
}
