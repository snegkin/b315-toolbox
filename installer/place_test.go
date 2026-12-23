package main

import "testing"

func TestPick(t *testing.T) {
	spots, at := parseSpace("INT 36000\nUSB sda1 6400000\nAT xray sda1 30000\nAT xray int 30000\nOK")
	if len(spots) != 2 || spots[0].id != "int" || at["xray"] != "int" {
		t.Fatal(spots, at)
	}
	need := func(kb int64) func(string) int64 { return func(string) int64 { return kb } }
	say := func(a string) func(string) string { return func(string) string { return a } }
	for i, c := range []struct {
		kb        int64
		cur, want string
		ask       func(string) string
		at        string
		move, bad bool
	}{
		{14000, "", "", nil, "int", false, false},         // помещается: внутренняя память
		{30000, "", "", say("1"), "sda1", false, false},   // не помещается: флешка без вопроса
		{14000, "", "", say("2"), "sda1", false, false},   // выбор человека
		{14000, "", "", say(""), "int", false, false},     // Enter
		{14000, "sda1", "", nil, "sda1", false, false},    // обновление на месте
		{14000, "sda1", "", say("1"), "int", true, false}, // перенос
		{30000, "int", "", nil, "int", false, false},      // стоящее обновляется и без запаса
		{14000, "", "usb", nil, "sda1", false, false},     // ключ -place
		{30000, "", "int", nil, "", false, true},          // ключ, но места нет
		{9000000, "", "", say("1"), "", false, true},      // нигде нет места
	} {
		got := pick("x", need(c.kb), spots, c.cur, c.want, c.ask)
		if got.at != c.at || got.move != c.move || (got.err != nil) != c.bad {
			t.Errorf("%d: %+v", i, got)
		}
	}
	if c := pick("x", need(100), spots[:1], "", "usb", nil); c.err == nil {
		t.Error("флешки нет, а место нашлось")
	}
}
