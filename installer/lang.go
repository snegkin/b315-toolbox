package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"
	"unicode"
)

// Словарь собирает tools/i18n.py из lang/en.tsv. Ключ: русская строка, вместо подстановок %.
//
//go:embed en.json
var enJSON []byte

var english = pickLang(os.Args[1:], sysLang)

var dict = func() map[string]string {
	m := map[string]string{}
	if json.Unmarshal(enJSON, &m) != nil {
		panic("en.json")
	}
	return m
}()

// pickLang — ключ -lang главнее языка системы; не русский, значит английский
func pickLang(args []string, sys func() string) bool {
	l := ""
	for i, a := range args {
		if a = strings.TrimLeft(a, "-"); a == "lang" && i+1 < len(args) {
			l = args[i+1]
		} else if x, ok := strings.CutPrefix(a, "lang="); ok {
			l = x
		}
	}
	if l == "" {
		l = sys()
	}
	return !strings.HasPrefix(strings.ToLower(l), "ru")
}

var verbs = regexp.MustCompile(`%[.0-9]*[a-z]|%`)

// T — перевод строки или образца для Printf; пробелы и переводы строк по краям сохраняются
func T(s string) string {
	if !english {
		return s
	}
	k := strings.TrimSpace(s)
	e, ok := dict[verbs.ReplaceAllString(k, "%")]
	if !ok {
		return s
	}
	v, i := verbs.FindAllString(k, -1), 0
	e = regexp.MustCompile("%").ReplaceAllStringFunc(e, func(string) string { i++; return v[i-1] })
	return strings.Replace(s, k, e, 1)
}

func say(f string, a ...any) { out(fmt.Sprintf(T(f), a...)) }

// routerMsg — перевод готового сообщения роутера: целиком или по образцу
func routerMsg(s string) string {
	if !english || strings.IndexFunc(s, func(r rune) bool { return unicode.Is(unicode.Cyrillic, r) }) < 0 {
		return s
	}
	if e, ok := dict[s]; ok {
		return e
	}
	var keys []string
	for k := range dict {
		if strings.Contains(k, "%") {
			keys = append(keys, k)
		}
	}
	sort.Slice(keys, func(i, j int) bool {
		return len(keys[i]) > len(keys[j]) || len(keys[i]) == len(keys[j]) && keys[i] < keys[j]
	})
	for _, k := range keys {
		m := regexp.MustCompile("^" + strings.ReplaceAll(regexp.QuoteMeta(k), "%", "(.+?)") + "$").FindStringSubmatch(s)
		if m == nil {
			continue
		}
		i := 0
		return regexp.MustCompile("%").ReplaceAllStringFunc(dict[k], func(string) string { i++; return routerMsg(m[i]) })
	}
	return s
}

// low — первая буква строчная, но не в «USB»
func low(s string) string {
	r := []rune(s)
	if len(r) > 1 && !unicode.IsUpper(r[1]) {
		r[0] = unicode.ToLower(r[0])
	}
	return string(r)
}
