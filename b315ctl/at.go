package main

import (
	"context"
	"net/url"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var (
	atRe = regexp.MustCompile(`^(?i)AT[ -~]{0,400}$`)
	// запись IMEI: изменение идентификатора устройства страница не выполняет
	imeiRe = regexp.MustCompile(`\^CIMEI=|\^PHYNUM=IMEI,|\^NVWR(EX)?=0*,|\+EGMR=1`)
	// команды, после которых роутер может перестать загружаться или потеряет настройки
	riskRe = regexp.MustCompile(`\^(SFM|GODLOAD|SDLOAD|NVRSTSTTS|NVRESTORE|NVWR|NVWREX|NVM|FLASHINFO|DATALOCK|SETPORT|SECUBOOT|SIMLOCK|CARDLOCK|PHYNUM|TMODE|INFORRS|SHELL|USBSWITCH)=|\+CLCK=|\+CPWD=|&F`)
)

func atMain(f url.Values) {
	cmd := strings.TrimSpace(f.Get("cmd"))
	if !atRe.MatchString(cmd) {
		fail("Команда должна начинаться с AT, только латиница, до 400 знаков")
	}
	key := strings.ToUpper(strings.Join(strings.Fields(cmd), ""))
	if imeiRe.MatchString(key) {
		fail("Изменение IMEI на этой странице не поддерживается")
	}
	if riskRe.MatchString(key) && !strings.HasSuffix(key, "=?") && f.Get("sure") != "1" {
		out(M{"risk": 1})
		return
	}
	t, _ := strconv.Atoi(f.Get("wait"))
	if t < 1 || t > 120 {
		t = 10
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(t)*time.Second)
	defer cancel()
	b, err := exec.CommandContext(ctx, "atc", cmd).CombinedOutput()
	s := strings.ReplaceAll(string(b), "\r", "\n")
	var l []string
	for _, x := range strings.Split(s, "\n") {
		x = strings.TrimSpace(strings.Map(func(r rune) rune {
			if r < 32 || r == 0xfffd {
				return -1
			}
			return r
		}, x))
		if x != "" && !strings.HasPrefix(x, "Waiting for response") {
			l = append(l, x)
		}
	}
	if len(l) == 0 && err != nil {
		fail("Модем не ответил за " + strconv.Itoa(t) + " с")
	}
	out(M{"out": strings.Join(l, "\n")})
}
