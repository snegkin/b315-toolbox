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

func ask(q string) string {
	fmt.Print(q)
	s, err := in.ReadString('\n')
	if err != nil && s == "" {
		return "0"
	}
	return strings.TrimSpace(s)
}

func yes(q string) bool {
	a := strings.ToLower(ask(q + T(" (д/н): ")))
	return a == "д" || a == "да" || a == "y" || a == "yes"
}

var auto bool

func finish(code int) {
	if !auto {
		ask(T("\nНажмите Enter, чтобы закрыть. "))
	}
	os.Exit(code)
}

func must(err error, what string) {
	if err != nil {
		fmt.Printf("\n%s: %v\n", what, err)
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
	flag.Parse()
	auto = *sel != "" || *del
	if *where != "" && *where != "int" && *where != "usb" {
		must(errors.New(*where), T("Неизвестное место, нужно int или usb"))
	}
	say("B315 Toolbox %s — установка на Huawei B315s-22\n\n", version)

	tries := 0
	login := func() string {
		if tries++; *pw != "" && tries == 1 {
			return *pw
		}
		return ask(T("Пароль страницы управления: "))
	}
	r, err := connect(*host, login)
	if errors.Is(err, errAuth) {
		must(err, T("Не удалось войти в роутер"))
	}
	if err != nil {
		offerUnlock(*host, err)
		r, err = connect(*host, login)
		must(err, T("Прошивка записана, но telnet не открылся. Перезагрузите роутер и запустите программу снова"))
	}
	_, err = r.run("/system/bin/busybox mkdir -p "+up+"; /system/bin/busybox chmod 700 "+up, 10*time.Second)
	must(err, T("Нет связи с роутером"))
	_, err = r.send(bytes.NewReader(script), int64(len(script)), up+"/install.sh", "")
	must(err, T("Не удалось передать файлы"))
	info, err := r.step("check", 30*time.Second)
	if err != nil && strings.Contains(err.Error(), T("Нужна модифицированная")) && !auto {
		// прошивка уже открыта, не хватает только модифицированной страницы
		offerUnlock(*host, err)
		say("Запустите программу ещё раз, чтобы поставить B315 Toolbox.\n")
		finish(0)
	}
	if err != nil {
		r.run("/system/bin/busybox rm -rf "+up, 10*time.Second)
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

	todo := map[string]bool{}
	if *del {
		remove(r)
		return
	}
	if auto {
		for _, x := range strings.Split(*sel, ",") {
			known := false
			for _, p := range parts {
				known = known || p.id == x
			}
			if !known {
				must(errors.New(x), T("Неизвестная часть"))
			}
			todo[x] = true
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
		case "3":
			if yes(T("Удалить всё, что поставила программа?")) {
				remove(r)
			}
			return
		default:
			r.step("finish", time.Minute)
			return
		}
	}
	if todo["entware"] { // нужны свежие службы, а старая поддержка дисков занимает /opt
		if v["VER"] != version {
			todo["base"] = true
		}
		if strings.Contains(v["HAVE"], "usb") && v["OBT"] != "1" {
			todo["usb"] = true
		}
	}
	install(r, todo)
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

func install(r *router, todo map[string]bool) {
	fmt.Println()
	bad, noBase := 0, false
	var plan map[string]choice
	for _, p := range parts {
		if !todo[p.id] {
			continue
		}
		if placed(p.id) && plan == nil { // после поддержки дисков: без неё флешку не видно
			plan = choose(r, todo)
		}
		fmt.Println(p.title)
		var err error
		if c := plan[p.id]; placed(p.id) && c.err != nil {
			bad++
			say("  Не установлено: %v\n", c.err)
			continue
		}
		switch p.id {
		case "base":
			if _, err = r.send(bytes.NewReader(base), int64(len(base)), up+"/base.tgz", T("файлы")); err == nil {
				_, err = r.run("cd "+up+" && /system/bin/busybox gzip -dc base.tgz | /system/bin/busybox tar x -f - ; cd /", time.Minute)
			}
			if err == nil {
				_, err = r.step("base "+version, 2*time.Minute)
			}
		case "agh", "usb", "entware":
			var f *os.File
			if f, err = os.Open(filepath.Join(filesDir(), p.file)); err == nil {
				st, _ := f.Stat()
				if _, err = r.send(f, st.Size(), up+"/"+p.file, T("файлы")); err == nil {
					t := 3 * time.Minute
					cmd := p.id
					if p.id == "entware" {
						say("  Распаковка, это может занять несколько минут\n")
						t = 15 * time.Minute
						cmd += " " + plan[p.id].at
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
			say("  Не установлено: %v\n", err)
			if noBase = p.id == "base"; noBase {
				break
			}
			continue
		}
		say("  Готово\n")
	}
	s, err := r.step("finish", 2*time.Minute)
	must(err, T("Не удалось завершить установку"))
	for _, l := range strings.Split(s, "\n") {
		if u, ok := strings.CutPrefix(strings.TrimSpace(l), "URL "); ok && !noBase {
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
	sum, err := r.send(bytes.NewReader(b), int64(len(b)), d+"/"+p.id+".new", T("программа"))
	if err != nil {
		return err
	}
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

func remove(r *router) {
	all := ""
	if !auto && yes(T("Стереть и настройки страницы: пароль, правила, подписки VPN?")) {
		all = " all"
	}
	_, err := r.step("remove"+all, 2*time.Minute)
	must(err, T("Не удалось удалить"))
	say("Удалено. Выключите и включите роутер. Папку b315 на флешке можно стереть вручную.\n")
	finish(0)
}
