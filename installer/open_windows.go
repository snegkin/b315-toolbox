package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"unsafe"
)

// openWindow — Edge или Chrome без адресной строки, иначе браузер по умолчанию
func openWindow(url string) error {
	for _, b := range []string{`Microsoft\Edge\Application\msedge.exe`, `Google\Chrome\Application\chrome.exe`} {
		for _, e := range []string{"ProgramFiles(x86)", "ProgramFiles", "LocalAppData"} {
			d := os.Getenv(e)
			if d == "" {
				continue
			}
			p := filepath.Join(d, b)
			if _, err := os.Stat(p); err == nil && exec.Command(p, "--app="+url, "--window-size=820,860", "--no-first-run").Start() == nil {
				return nil
			}
		}
	}
	return openBrowser(url)
}

func openBrowser(url string) error {
	return exec.Command(filepath.Join(os.Getenv("SystemRoot"), "System32", "rundll32.exe"), "url.dll,FileProtocolHandler", url).Start()
}

// hideConsole убирает чёрное окно, если его открыли только ради нас; консоль человека не трогаем
func hideConsole() {
	k := syscall.NewLazyDLL("kernel32.dll")
	var ids [2]uint32
	if n, _, _ := k.NewProc("GetConsoleProcessList").Call(uintptr(unsafe.Pointer(&ids[0])), 2); n == 1 {
		k.NewProc("FreeConsole").Call()
	}
}
