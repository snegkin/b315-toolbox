//go:build !windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
)

func openWindow(url string) error {
	for _, b := range []string{"google-chrome", "chromium", "microsoft-edge"} {
		if p, err := exec.LookPath(b); err == nil {
			c := exec.Command(p, "--app="+url)
			if c.Start() == nil {
				go c.Wait()
				return nil
			}
		}
	}
	return openBrowser(url)
}

func openBrowser(url string) error {
	c := exec.Command("xdg-open", url)
	err := c.Start()
	if err == nil {
		go c.Wait()
	}
	return err
}

func hideConsole() {}

func stty(args ...string) (string, error) {
	c := exec.Command("stty", args...)
	c.Stdin = os.Stdin
	b, err := c.Output()
	return strings.TrimSpace(string(b)), err
}

// termMode готовит клавиатуру: raw = по одной клавише для меню, иначе только прячет ввод. Возвращает отмену.
func termMode(raw bool) (func(), error) {
	old, err := stty("-g")
	if err != nil {
		return nil, err
	}
	a := []string{"-echo"}
	if raw {
		a = []string{"-echo", "-icanon", "-isig", "min", "1", "time", "0"}
	}
	if _, err = stty(a...); err != nil {
		return nil, err
	}
	return func() { stty(old) }, nil
}

func termOK() bool { t := os.Getenv("TERM"); return t != "" && t != "dumb" }

func termWidth() int {
	h, w := 0, 0
	if s, err := stty("size"); err == nil {
		fmt.Sscan(s, &h, &w)
	}
	return w
}
