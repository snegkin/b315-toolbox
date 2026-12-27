//go:build !windows

package main

import "os/exec"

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
