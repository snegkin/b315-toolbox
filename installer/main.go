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
	{"base", "Страница управления: модем, SMS, AT-команды, сеть, файрвол, TTL, доступ", ""},
	{"agh", "Блокировка рекламы AdGuard Home", "agh.tgz"},
	{"usb", "Общий доступ к USB-диску, NTFS и exFAT", "usb.tgz"},
	{"xray", "VPN: xray (рекомендуется)", "xray.gz"},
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
	a := strings.ToLower(ask(q + " (д/н): "))
	return a == "д" || a == "да" || a == "y" || a == "yes"
}

var auto bool

func finish(code int) {
	if !auto {
		ask("\nНажмите Enter, чтобы закрыть. ")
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
	host := flag.String("host", "192.168.8.1", "адрес роутера")
	sel := flag.String("parts", "", "части через запятую: base,agh,usb,xray,sing-box; без вопросов")
	del := flag.Bool("remove", false, "удалить всё и вернуть заводские файлы; без вопросов")
	pw := flag.String("pass", "", "пароль telnet, если он включён")
	flag.Parse()
	auto = *sel != "" || *del
	fmt.Printf("B315 Toolbox %s — установка на Huawei B315s-22\n\n", version)

	tries := 0
	r, err := connect(*host, func() string {
		if tries++; *pw != "" && tries == 1 {
			return *pw
		}
		return ask("Пароль страницы управления: ")
	})
	if errors.Is(err, errAuth) {
		must(err, "Не удалось войти в роутер")
	}
	if err != nil {
		fmt.Printf("Роутер %s не открыл telnet (%v).\n", *host, err)
		fmt.Println("Проверьте, что компьютер подключён к роутеру, а на роутере стоит модифицированная прошивка с открытым telnet.")
		finish(1)
	}
	_, err = r.run("/system/bin/busybox mkdir -p "+up+"; /system/bin/busybox chmod 700 "+up, 10*time.Second)
	must(err, "Нет связи с роутером")
	_, err = r.send(bytes.NewReader(script), int64(len(script)), up+"/install.sh", "")
	must(err, "Не удалось передать файлы")
	info, err := r.step("check", 30*time.Second)
	if err != nil {
		r.run("/system/bin/busybox rm -rf "+up, 10*time.Second)
	}
	must(err, "Роутер не подходит")
	v := map[string]string{}
	for _, l := range strings.Split(info, "\n") {
		k, x, _ := strings.Cut(strings.TrimSpace(l), " ")
		v[k] = x
	}
	if !strings.Contains(v["MODEL"], "B315") {
		fmt.Printf("Модель роутера: %q. Программа проверена только на B315s-22.\n", v["MODEL"])
		if auto || !yes("Продолжить на свой страх и риск?") {
			finish(1)
		}
	}
	fmt.Printf("Роутер: %s. Установлено: %s\n", v["MODEL"], strings.TrimSpace(or(v["VER"], "ничего")+" "+v["HAVE"]))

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
				must(errors.New(x), "Неизвестная часть")
			}
			todo[x] = true
		}
	} else {
		fmt.Println("\n1  Установить или обновить всё\n2  Выбрать части\n3  Удалить и вернуть заводские файлы\n0  Выход")
		switch ask("Выберите: ") {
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
			if yes("Удалить всё, что поставила программа?") {
				remove(r)
			}
			return
		default:
			r.step("finish", time.Minute)
			return
		}
	}
	install(r, todo)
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
	for _, p := range parts {
		if !todo[p.id] {
			continue
		}
		fmt.Println(p.title)
		var err error
		switch p.id {
		case "base":
			if _, err = r.send(bytes.NewReader(base), int64(len(base)), up+"/base.tgz", "файлы"); err == nil {
				_, err = r.run("cd "+up+" && /system/bin/busybox gzip -dc base.tgz | /system/bin/busybox tar x -f - ; cd /", time.Minute)
			}
			if err == nil {
				_, err = r.step("base "+version, 2*time.Minute)
			}
		case "agh", "usb":
			var f *os.File
			if f, err = os.Open(filepath.Join(filesDir(), p.file)); err == nil {
				st, _ := f.Stat()
				if _, err = r.send(f, st.Size(), up+"/"+p.file, "файлы"); err == nil {
					_, err = r.step(p.id, 3*time.Minute)
				}
				f.Close()
				r.run("/system/bin/busybox rm "+up+"/"+p.file, 10*time.Second)
			}
		default:
			err = core(r, p)
		}
		if err != nil {
			bad++
			fmt.Printf("  Не установлено: %v\n", err)
			if noBase = p.id == "base"; noBase {
				break
			}
			continue
		}
		fmt.Println("  Готово")
	}
	s, err := r.step("finish", 2*time.Minute)
	must(err, "Не удалось завершить установку")
	for _, l := range strings.Split(s, "\n") {
		if u, ok := strings.CutPrefix(strings.TrimSpace(l), "URL "); ok && !noBase {
			fmt.Printf("\nОткройте %s и задайте пароль. Дополнения и VPN включаются там же.\n", u)
			fmt.Println("Telnet пока открыт для всех в домашней сети: закройте его или поставьте пароль в разделе «Доступ».")
		}
	}
	if bad > 0 {
		finish(1)
	}
	finish(0)
}

// core — программа VPN: во внутреннюю память, а если не помещается, на флешку
func core(r *router, p part) error {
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
	s, err := r.step(fmt.Sprintf("place %d", len(b)>>10), time.Minute)
	if err != nil {
		return err
	}
	_, d, _ := strings.Cut(s, "DIR ")
	d = strings.TrimSpace(strings.Split(d, "\n")[0])
	if d == "" || strings.ContainsAny(d, "'\" ") {
		return errors.New("роутер не нашёл место для программы")
	}
	sum, err := r.send(bytes.NewReader(b), int64(len(b)), d+"/"+p.id+".new", "программа")
	if err != nil {
		return err
	}
	_, err = r.step(fmt.Sprintf("core %s '%s' %s", p.id, d, sum), 3*time.Minute)
	if err == nil {
		fmt.Println("  Место:", d)
	}
	return err
}

func remove(r *router) {
	all := ""
	if !auto && yes("Стереть и настройки страницы: пароль, правила, подписки VPN?") {
		all = " all"
	}
	_, err := r.step("remove"+all, 2*time.Minute)
	must(err, "Не удалось удалить")
	fmt.Println("Удалено. Выключите и включите роутер. Папку b315 на флешке можно стереть вручную.")
	finish(0)
}
