package main

import "syscall"

func sysLang() string {
	id, _, _ := syscall.NewLazyDLL("kernel32.dll").NewProc("GetUserDefaultUILanguage").Call()
	if id&0x3ff == 0x19 { // LANG_RUSSIAN
		return "ru"
	}
	return "en"
}
