// B315 Toolbox: установка на Huawei B315s-22 по открытому telnet. Одна программа для Linux и Windows.
package main

import (
	"bufio"
	"bytes"
	"compress/gzip"
	_ "embed"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

//go:embed base.tgz
var base []byte

//go:embed install.sh
var script []byte

var version = "dev"

const up = "/online/b315up"

type part struct{ id, title, file string }

var parts = []part{
	{"base", T("Страница управления: модем, SMS, AT-команды, сеть, файрвол, TTL, доступ"), ""},
	{"agh", T("Блокировка рекламы AdGuard Home"), "agh.tgz"},
	{"usb", T("Общий доступ к USB-диску, NTFS и exFAT"), "usb.tgz"},
	{"entware", T("Entware: дополнительные программы"), "entware.tgz"},
	{"xray", T("VPN: xray (рекомендуется)"), "xray.gz"},
	{"sing-box", "VPN: sing-box", "sing-box.gz"},
}

var in = bufio.NewReader(os.Stdin)

// out — весь вывод программы: в консоль или в журнал окна
func out(s string) {
	if win != nil {
		win.print(s)
		return
	}
	stopClock()
	fmt.Print(percentRe.ReplaceAllStringFunc(s, func(p string) string { // полоска перед процентами
		n, _ := strconv.Atoi(strings.TrimSuffix(strings.TrimSpace(p), "%"))
		n = min(n/5, 20)
		return strings.Repeat("█", n) + strings.Repeat("░", 20-n) + " " + p
	}))
}

var percentRe = regexp.MustCompile(`\d+% \n?$`)

func ask(q string) string {
	if win != nil {
		return win.ask(q, "text")
	}
	stopClock()
	fmt.Print(q)
	s, err := in.ReadString('\n')
	if err != nil && s == "" {
		return "0"
	}
	return strings.TrimSpace(s)
}

// askPass — как ask, но окно прячет введённое
func askPass(q string) string {
	if win != nil {
		return win.ask(q, "pass")
	}
	defer hideInput()()
	return ask(q)
}

func yes(q string) bool {
	if win != nil {
		return win.ask(q, "yes") == "y"
	}
	a := strings.ToLower(ask(q + T(" (д/н): ")))
	return a == "д" || a == "да" || a == "y" || a == "yes"
}

var auto bool

func finish(code int) {
	if win != nil {
		panic(exitCode(code)) // конец работы, а не программы: ловит window.job
	}
	if !auto {
		ask(T("\nНажмите Enter, чтобы закрыть. "))
	}
	os.Exit(code)
}

func must(err error, what string) {
	if err != nil {
		out(fmt.Sprintf("\n%s: %v\n", what, err))
		finish(1)
	}
}

// filesDir — папка files рядом с программой
func filesDir() string {
	if p, err := os.Executable(); err == nil {
		if q, err := filepath.EvalSymlinks(p); err == nil {
			p = q
		}
		return filepath.Join(filepath.Dir(p), "files")
	}
	return "files"
}

func main() {
	host := flag.String("host", "192.168.8.1", T("адрес роутера"))
	sel := flag.String("parts", "", T("части через запятую: base,agh,usb,entware,xray,sing-box; без вопросов"))
	del := flag.Bool("remove", false, T("удалить всё и вернуть заводские файлы; без вопросов"))
	where = flag.String("place", "", T("куда ставить Entware и VPN: int (внутренняя память) или usb (флешка); по умолчанию выбирается сама"))
	pw := flag.String("pass", "", T("пароль telnet, если он включён"))
	flag.String("lang", "", "ru / en")
	useGUI := flag.Bool("gui", runtime.GOOS == "windows", T("окно с галочками вместо вопросов в консоли; -gui=false выключает"))
	flag.Parse()
	given := false
	flag.Visit(func(f *flag.Flag) { given = given || f.Name == "host" })
	auto = *sel != "" || *del
	if *where != "" && *where != "int" && *where != "usb" {
		must(errors.New(*where), T("Неизвестное место, нужно int или usb"))
	}
	if *useGUI && !auto {
		err := runGUI(*host, *pw, given)
		if err == nil {
			return
		}
		say("Окно не открылось (%v), продолжаем здесь.\n\n", err)
	}
	say("B315 Toolbox %s — установка на Huawei B315s-22\n\n", version)
	if !auto {
		*host = askHost(locate(*host, given))
	}
	r, v := prepare(*host, pw)

	todo := map[string]bool{}
	if *del {
		remove(r, false)
		return
	}
	if auto {
		for _, x := range strings.Split(*sel, ",") {
			known := false
			for _, p := range parts {
				known = known || p.id == x
			}
			if x == junk && v["JUNK"] == "" {
				say("Остатков перепрошивки нет\n")
				continue
			}
			if known = known || x == junk; !known {
				r.clean()
				must(errors.New(x), T("Неизвестная часть"))
			}
			todo[x] = true
		}
	} else if act, ok := runTUI(r, v, todo); ok { // меню с галочками, если терминал его умеет
		switch act {
		case "remove":
			if yes(T("Удалить всё, что поставила программа?")) {
				remove(r, yes(T("Стереть и настройки страницы: пароль, правила, подписки VPN?")))
			}
			return
		case "quit":
			r.step("finish", time.Minute)
			return
		}
	} else {
		say("\n1  Установить или обновить всё\n2  Выбрать части\n3  Удалить и вернуть заводские файлы\n0  Выход\n")
		switch ask(T("Выберите: ")) {
		case "1":
			for _, p := range parts {
				todo[p.id] = true
			}
		case "2":
			todo["base"] = true
			for _, p := range parts[1:] {
				todo[p.id] = yes(p.title)
			}
			if v["JUNK"] != "" {
				todo[junk] = yes(T("Удалить остатки перепрошивки"))
			}
		case "3":
			if yes(T("Удалить всё, что поставила программа?")) {
				remove(r, yes(T("Стереть и настройки страницы: пароль, правила, подписки VPN?")))
			}
			return
		default:
			r.step("finish", time.Minute)
			return
		}
	}
	needs(todo, v)
	install(r, todo)
}

// prepare — войти в роутер, передать install.sh и узнать, что стоит. pass запоминает подошедший пароль.
func prepare(host string, pass *string) (*router, map[string]string) {
	job = meter{pct: -1}
	job.stage(T("вхожу в роутер"), 0, 0, false)
	tries := 0
	login := func() string {
		if tries++; *pass == "" || tries > 1 {
			*pass = askPass(T("Пароль страницы управления: "))
		}
		return *pass
	}
	r, err := connect(host, login)
	if errors.Is(err, errAuth) {
		*pass = ""
		must(err, T("Не удалось войти в роутер"))
	}
	if err != nil {
		offerUnlock(host, err)
		r, err = connect(host, login)
		must(err, T("Прошивка записана, но telnet не открылся. Перезагрузите роутер и запустите программу снова"))
	}
	job.stage(T("передаю установщик и проверяю прошивку"), 0, 0, false)
	_, err = r.run("/system/bin/busybox mkdir -p "+up+"; /system/bin/busybox chmod 700 "+up, 10*time.Second)
	must(err, T("Нет связи с роутером"))
	_, err = r.send(bytes.NewReader(script), int64(len(script)), up+"/install.sh", "")
	must(err, T("Не удалось передать файлы"))
	info, err := r.step("check", 30*time.Second)
	if err != nil && strings.Contains(err.Error(), T("Нужна модифицированная")) && !auto {
		// прошивка уже открыта, не хватает только модифицированной страницы
		offerUnlock(host, err)
		say("Запустите программу ещё раз, чтобы поставить B315 Toolbox.\n")
		finish(0)
	}
	if err != nil {
		r.clean()
	}
	must(err, T("Роутер не подходит"))
	v := map[string]string{}
	for _, l := range strings.Split(info, "\n") {
		k, x, _ := strings.Cut(strings.TrimSpace(l), " ")
		v[k] = x
	}
	if !strings.Contains(v["MODEL"], "B315") {
		say("Модель роутера: %q. Программа проверена только на B315s-22.\n", v["MODEL"])
		if auto || !yes(T("Продолжить на свой страх и риск?")) {
			finish(1)
		}
	}
	say("Роутер: %s. Установлено: %s\n", v["MODEL"], strings.TrimSpace(or(v["VER"], T("ничего"))+" "+v["HAVE"]))
	return r, v
}

// clean — убрать с роутера временную папку установщика
func (r *router) clean() { r.run("/system/bin/busybox rm -rf "+up, 10*time.Second) }

// needs добавляет части, без которых выбранные не заработают
func needs(todo map[string]bool, v map[string]string) {
	if todo[junk] && v["VER"] != version { // удаляет служба, а в старой версии она не умеет
		todo["base"] = true
	}
	if todo["entware"] { // нужны свежие службы, а старая поддержка дисков занимает /opt
		if v["VER"] != version {
			todo["base"] = true
		}
		if strings.Contains(v["HAVE"], "usb") && v["OBT"] != "1" {
			todo["usb"] = true
		}
	}
}

// offerUnlock — telnet закрыт или страница заводская: объяснить почему и предложить подготовить роутер
func offerUnlock(host string, why error) {
	c := &http.Client{Timeout: 6 * time.Second}
	if x, err := c.Get("http://" + net.JoinHostPort(host, "5080") + "/cgi-bin/api.cgi?a=hello"); err == nil {
		b, _ := io.ReadAll(io.LimitReader(x.Body, 4096))
		x.Body.Close()
		if strings.Contains(string(b), `"setup"`) {
			say("B315 Toolbox уже стоит, но telnet закрыт. Включите его в разделе «Доступ» на http://%s:5080 и запустите программу снова.\n", host)
			finish(1)
		}
	}
	x, err := c.Get("http://" + host + "/api/webserver/SesTokInfo")
	if err != nil {
		say("Роутер %s не отвечает (%v). Проверьте, что компьютер подключён к нему.\n", host, why)
		finish(1)
	}
	x.Body.Close()
	if !huawei(host) {
		say("По адресу %s отвечает не роутер Huawei. Проверьте адрес.\n", host)
		finish(1)
	}
	say("Роутер работает на заводской прошивке или telnet в нём закрыт.\n")
	if auto {
		say("Подготовка роутера возможна только с вопросами: запустите программу без параметров.\n")
		finish(1)
	}
	say("Программа может записать модифицированную прошивку через обычное обновление, без вскрытия корпуса.\n")
	if !yes(T("Подготовить роутер?")) {
		finish(1)
	}
	must(unlock(host), T("Подготовка не выполнена"))
}

func or(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// mark — состояние части для окна
func mark(id, state, why string) {
	if win != nil {
		win.mark(id, state, why)
	}
}

var pageURL string // адрес страницы управления после установки

func install(r *router, todo map[string]bool) {
	out("\n")
	bad, noBase := 0, false
	var plan map[string]choice
	of, total := 0, int64(0)
	for _, p := range parts {
		if todo[p.id] {
			of, total = of+1, total+weight(p)
		}
	}
	if todo[junk] {
		of, total = of+1, total+junkWeight
	}
	job.plan(of, total)
	sweep := func() { // после страницы, но до остального: ему нужно место
		if !todo[junk] {
			return
		}
		todo[junk] = false
		job.next(T("Удалить остатки перепрошивки"), junkWeight)
		mark(junk, "run", "")
		job.stage(T("удаляю"), 0, 100, false)
		s, err := r.step("junk", 2*time.Minute)
		for _, l := range strings.Split(s, "\n") {
			if f, ok := strings.CutPrefix(strings.TrimSpace(l), "FILE "); ok {
				out("    " + f + "\n")
			}
		}
		if err != nil {
			bad++
			mark(junk, "bad", err.Error())
			say("  Не удалено: %v\n", err)
			return
		}
		mark(junk, "ok", "")
		say("  Готово\n")
	}
	for _, p := range parts {
		if p.id != "base" {
			sweep()
		}
		if !todo[p.id] {
			continue
		}
		if placed(p.id) && plan == nil { // после поддержки дисков: без неё флешку не видно
			job.stage(T("смотрю, где сколько места"), 100, 100, false)
			plan = choose(r, todo)
		}
		job.next(p.title, weight(p))
		mark(p.id, "run", "")
		var err error
		if c := plan[p.id]; placed(p.id) && c.err != nil {
			bad++
			mark(p.id, "bad", c.err.Error())
			say("  Не установлено: %v\n", c.err)
			continue
		}
		switch p.id {
		case "base":
			if _, err = r.send(bytes.NewReader(base), int64(len(base)), up+"/base.tgz", T("передаю файлы")); err == nil {
				job.stage(T("распаковываю"), 60, 70, false)
				_, err = r.run("cd "+up+" && /system/bin/busybox gzip -dc base.tgz | /system/bin/busybox tar x -f - ; cd /", time.Minute)
			}
			if err == nil {
				job.stage(T("ставлю страницу и перезапускаю службы"), 70, 100, false)
				_, err = r.step("base "+version, 2*time.Minute)
			}
		case "agh", "usb", "entware":
			var f *os.File
			if f, err = os.Open(filepath.Join(filesDir(), p.file)); err == nil {
				st, _ := f.Stat()
				if _, err = r.send(f, st.Size(), up+"/"+p.file, T("передаю файлы")); err == nil {
					t := 3 * time.Minute
					cmd := p.id
					if p.id == "entware" {
						t = 15 * time.Minute
						cmd += " " + plan[p.id].at
						job.stage(T("распаковываю, это может занять несколько минут"), 60, 100, false)
					} else {
						job.stage(T("распаковываю и устанавливаю"), 60, 100, false)
					}
					_, err = r.step(cmd, t)
				}
				f.Close()
				r.run("/system/bin/busybox rm "+up+"/"+p.file, 10*time.Second)
			}
		default:
			err = core(r, p, plan[p.id])
		}
		if err != nil {
			bad++
			mark(p.id, "bad", err.Error())
			say("  Не установлено: %v\n", err)
			if noBase = p.id == "base"; noBase {
				break
			}
			continue
		}
		mark(p.id, "ok", "")
		say("  Готово\n")
	}
	job.finish(T("завершаю установку и убираю временные файлы"))
	s, err := r.step("finish", 2*time.Minute)
	must(err, T("Не удалось завершить установку"))
	for _, l := range strings.Split(s, "\n") {
		if u, ok := strings.CutPrefix(strings.TrimSpace(l), "URL "); ok && !noBase {
			pageURL = u
			say("\nОткройте %s и войдите с паролем от заводской страницы роутера. Дополнения и VPN включаются там же.\n", u)
			say("Telnet пока открыт для всех в домашней сети: закройте его или поставьте пароль в разделе «Доступ».\n")
		}
	}
	if bad > 0 {
		finish(1)
	}
	finish(0)
}

// core — программа VPN в выбранном месте
func core(r *router, p part, c choice) error {
	f, err := os.Open(filepath.Join(filesDir(), p.file))
	if err != nil {
		return err
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	b, err := io.ReadAll(z)
	if err != nil {
		return err
	}
	s, err := r.step(fmt.Sprintf("place %d %s %s", len(b)>>10, p.id, c.at), time.Minute)
	if err != nil {
		return err
	}
	_, d, _ := strings.Cut(s, "DIR ")
	d = strings.TrimSpace(strings.Split(d, "\n")[0])
	if d == "" || strings.ContainsAny(d, "'\" ") {
		return errors.New(T("роутер не нашёл место для программы"))
	}
	sum, err := r.send(bytes.NewReader(b), int64(len(b)), d+"/"+p.id+".new", T("передаю программу"))
	if err != nil {
		return err
	}
	job.stage(T("проверяю и включаю программу"), 60, 100, false)
	move := ""
	if c.move {
		move = " move"
	}
	_, err = r.step(fmt.Sprintf("core %s '%s' %s%s", p.id, d, sum, move), 3*time.Minute)
	if err == nil {
		say("  Место: %s\n", d)
	}
	return err
}

func remove(r *router, settings bool) {
	all := ""
	if settings {
		all = " all"
	}
	job.stage(T("останавливаю службы и возвращаю заводские файлы"), 0, 0, false)
	_, err := r.step("remove"+all, 2*time.Minute)
	must(err, T("Не удалось удалить"))
	say("Удалено. Выключите и включите роутер. Папку b315 на флешке можно стереть вручную.\n")
	finish(0)
}
