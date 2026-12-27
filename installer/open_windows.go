package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

var kernel32 = syscall.NewLazyDLL("kernel32.dll")

// openWindow — Edge, Chrome или их родственник без адресной строки, иначе любой другой браузер
func openWindow(url string) error {
	for _, p := range browsers() {
		if chromium(p) && exec.Command(p, "--app="+url, "--window-size=820,860", "--no-first-run").Start() == nil {
			return nil
		}
	}
	return openBrowser(url)
}

// openBrowser — обычная вкладка. Просить Windows открыть адрес нельзя: без браузера она запускает Internet Explorer.
func openBrowser(url string) error {
	for _, p := range browsers() {
		if exec.Command(p, url).Start() == nil {
			return nil
		}
	}
	return errors.New(T("не найден подходящий браузер"))
}

func chromium(p string) bool {
	switch strings.ToLower(filepath.Base(p)) {
	case "msedge.exe", "chrome.exe", "browser.exe", "brave.exe", "vivaldi.exe", "chromium.exe": // browser.exe: Яндекс
		return true
	}
	return false
}

// browsers — программы браузеров: сначала обычные места, затем все, что записались в реестр, кроме IE
func browsers() (l []string) {
	add := func(p string) {
		if st, err := os.Stat(p); err != nil || st.IsDir() || strings.EqualFold(filepath.Base(p), "iexplore.exe") {
			return
		}
		for _, x := range l {
			if strings.EqualFold(x, p) {
				return
			}
		}
		l = append(l, p)
	}
	for _, b := range []string{`Microsoft\Edge\Application\msedge.exe`, `Google\Chrome\Application\chrome.exe`} {
		for _, e := range []string{"ProgramFiles(x86)", "ProgramFiles", "LocalAppData"} {
			if d := os.Getenv(e); d != "" {
				add(filepath.Join(d, b))
			}
		}
	}
	const base = `SOFTWARE\Clients\StartMenuInternet`
	for _, root := range []syscall.Handle{syscall.HKEY_CURRENT_USER, syscall.HKEY_LOCAL_MACHINE} {
		for _, k := range regKeys(root, base) {
			add(exeOf(regDefault(root, base+`\`+k+`\shell\open\command`)))
		}
	}
	return
}

// exeOf — путь программы из команды вида "C:\путь\x.exe" ключи
func exeOf(cmd string) string {
	cmd = strings.TrimSpace(cmd)
	if s, ok := strings.CutPrefix(cmd, `"`); ok {
		s, _, _ = strings.Cut(s, `"`)
		return s
	}
	if i := strings.Index(strings.ToLower(cmd), ".exe"); i >= 0 {
		return cmd[:i+4]
	}
	return cmd
}

func regOpen(root syscall.Handle, path string) (h syscall.Handle, ok bool) {
	p, err := syscall.UTF16PtrFromString(path)
	return h, err == nil && syscall.RegOpenKeyEx(root, p, 0, syscall.KEY_READ, &h) == nil
}

func regKeys(root syscall.Handle, path string) (l []string) {
	h, ok := regOpen(root, path)
	if !ok {
		return
	}
	defer syscall.RegCloseKey(h)
	for i := uint32(0); ; i++ {
		var b [256]uint16
		n := uint32(len(b))
		if syscall.RegEnumKeyEx(h, i, &b[0], &n, nil, nil, nil, nil) != nil {
			return
		}
		l = append(l, syscall.UTF16ToString(b[:n]))
	}
}

func regDefault(root syscall.Handle, path string) string {
	h, ok := regOpen(root, path)
	if !ok {
		return ""
	}
	defer syscall.RegCloseKey(h)
	var b [1024]uint16
	var typ uint32
	n := uint32(len(b) * 2)
	if syscall.RegQueryValueEx(h, nil, nil, &typ, (*byte)(unsafe.Pointer(&b[0])), &n) != nil || typ != syscall.REG_SZ && typ != syscall.REG_EXPAND_SZ {
		return ""
	}
	return syscall.UTF16ToString(b[:])
}

// hideConsole убирает чёрное окно, если его открыли только ради нас; консоль человека не трогаем
func hideConsole() {
	var ids [2]uint32
	if n, _, _ := kernel32.NewProc("GetConsoleProcessList").Call(uintptr(unsafe.Pointer(&ids[0])), 2); n == 1 {
		kernel32.NewProc("FreeConsole").Call()
	}
}

func setMode(h syscall.Handle, m uint32) error {
	if r, _, err := kernel32.NewProc("SetConsoleMode").Call(uintptr(h), uintptr(m)); r == 0 {
		return err
	}
	return nil
}

// termMode готовит клавиатуру: raw = по одной клавише для меню, иначе только прячет ввод. Возвращает отмену.
func termMode(raw bool) (func(), error) {
	const (
		processed, line, echo, vtIn = 1, 2, 4, 0x200 // режимы ввода
		vtOut                       = 1 | 4          // режимы вывода: управляющие коды
	)
	i, o := syscall.Handle(os.Stdin.Fd()), syscall.Handle(os.Stdout.Fd())
	var im, om uint32
	if err := syscall.GetConsoleMode(i, &im); err != nil {
		return nil, err
	}
	if !raw {
		return func() { setMode(i, im) }, setMode(i, im&^echo)
	}
	if err := syscall.GetConsoleMode(o, &om); err != nil {
		return nil, err
	}
	back := func() { setMode(i, im); setMode(o, om) }
	if err := setMode(o, om|vtOut); err != nil { // консоль старше Windows 10
		return nil, err
	}
	if err := setMode(i, im&^(processed|line|echo)|vtIn); err != nil {
		back()
		return nil, err
	}
	return back, nil
}

func termOK() bool { return true }

func termWidth() int {
	var b struct {
		size, cursor             [2]int16
		attr                     uint16
		left, top, right, bottom int16
		max                      [2]int16
	}
	if r, _, _ := kernel32.NewProc("GetConsoleScreenBufferInfo").Call(os.Stdout.Fd(), uintptr(unsafe.Pointer(&b))); r == 0 {
		return 0
	}
	return int(b.right-b.left) + 1
}
