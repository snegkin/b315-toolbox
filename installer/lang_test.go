package main

import "testing"

func TestLang(t *testing.T) {
	ru := func() string { return "ru_RU.UTF-8" }
	for _, x := range []struct {
		args []string
		sys  func() string
		en   bool
	}{{nil, ru, false}, {nil, func() string { return "de_DE" }, true}, {[]string{"-lang", "en"}, ru, true}, {[]string{"--lang=ru"}, func() string { return "C" }, false}} {
		if got := pickLang(x.args, x.sys); got != x.en {
			t.Errorf("%v: %v", x.args, got)
		}
	}
	defer func(o bool) { english = o }(english)
	english = true
	for a, b := range map[string]string{
		"\r  передаю прошивку: %d%% ": "\r  sending the firmware: %d%% ",
		"\nКуда поставить %s?\n":      "\nWhere to put %s?\n",
		"%s: свободно %s, нужно %s":   "%s: %s free, %s needed",
		"%.1f ГБ":                     "%.1f GB",
		"чего нет в словаре":          "чего нет в словаре",
	} {
		if got := T(a); got != b {
			t.Errorf("%q: %q", a, got)
		}
	}
	for a, b := range map[string]string{
		"Нет места в /data":                      "No space in /data",
		"Мало места: нужно 29 МБ, свободно 7 МБ": "Not enough space: 29 MB needed, 7 MB free",
	} {
		if got := routerMsg(a); got != b {
			t.Errorf("%q: %q", a, got)
		}
	}
	if low("USB drive sda1") != "USB drive sda1" || low("Internal memory") != "internal memory" || low("Флешка") != "флешка" {
		t.Error("low")
	}
	english = false
	if T("Готово") != "Готово" || routerMsg("Нет места в /data") != "Нет места в /data" {
		t.Error("русский изменился")
	}
}
