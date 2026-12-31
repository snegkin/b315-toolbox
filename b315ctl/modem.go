package main

import (
	"encoding/xml"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// USSD, точки доступа (APN) и антенны: всё это умеет заводская программа, нужен её пароль.
// USSD через AT+CUSD здесь не работает (ошибка 100), только так.

type ussdReq struct {
	XMLName  xml.Name `xml:"request"`
	Content  string   `xml:"content"`
	CodeType string   `xml:"codeType"` // заводская страница шлёт ровно слово «CodeType»
	Timeout  string   `xml:"timeout"`
}

var ussdRe = regexp.MustCompile(`^[0-9*#+]{1,60}$`)

func ussdSend(h *hilink, f url.Values) (M, error) {
	code := strings.Join(strings.Fields(f.Get("code")), "")
	if !ussdRe.MatchString(code) {
		return nil, hlMsg("USSD: только цифры, * и #, например *100#")
	}
	if _, err := h.call("/api/ussd/send", ussdReq{Content: code, CodeType: "CodeType"}); err != nil {
		return nil, ussdErr(err)
	}
	for i := 0; i < 30; i++ {
		time.Sleep(time.Second)
		b, err := h.call("/api/ussd/get", nil)
		if c, ok := err.(hlErr); ok && c == 111019 {
			continue // ответа ещё нет
		}
		if err != nil {
			h.call("/api/ussd/release", nil)
			return nil, ussdErr(err)
		}
		var r struct {
			Content string `xml:"content"`
		}
		if xml.Unmarshal(b, &r) != nil {
			break
		}
		// 1 — оператор ждёт ответа: пункт меню
		var s struct {
			Result int `xml:"result"`
		}
		if b, err := h.call("/api/ussd/status", nil); err == nil {
			xml.Unmarshal(b, &s)
		}
		return M{"text": strings.TrimSpace(r.Content), "more": s.Result == 1}, nil
	}
	h.call("/api/ussd/release", nil)
	return nil, hlMsg("Оператор не ответил за 30 секунд")
}

func ussdErr(err error) error {
	if c, ok := err.(hlErr); ok && c >= 111001 && c <= 111022 {
		return hlMsg("Оператор не принял запрос. Проверьте код, а если карта новая или долго лежала, USSD может быть временно закрыт")
	}
	return err
}

type hlMsg string

func (e hlMsg) Error() string { return string(e) }

type apn struct {
	Index        int
	IsValid      int
	Name         string
	ApnIsStatic  int
	ApnName      string
	DialupNum    string
	Username     string
	Password     string `xml:"Password,omitempty"`
	AuthMode     int
	DnsIsStatic  int
	PrimaryDns   string
	SecondaryDns string
	ReadOnly     int
	IPType       int `xml:"iptype"`
}

type apnReq struct {
	XMLName                    xml.Name `xml:"request"`
	Delete, SetDefault, Modify int
	Profile                    *struct {
		Index string
		apnBody
	} `xml:"Profile,omitempty"`
}

type apnBody struct {
	IsValid      int
	Name         string
	ApnIsStatic  int
	ApnName      string
	DialupNum    string
	Username     string
	Password     string
	AuthMode     int
	DnsIsStatic  int
	PrimaryDns   string
	SecondaryDns string
	ReadOnly     int
	IPType       int `xml:"iptype"`
}

func apnList(h *hilink) ([]apn, int, error) {
	b, err := h.call("/api/dialup/profiles", nil)
	if err != nil {
		return nil, 0, err
	}
	var r struct {
		CurrentProfile int
		P              []apn `xml:"Profiles>Profile"`
	}
	if xml.Unmarshal(b, &r) != nil {
		return nil, 0, hlMsg("Не удалось прочитать точки доступа")
	}
	return r.P, r.CurrentProfile, nil
}

var apnRe = regexp.MustCompile(`^[A-Za-z0-9._-]{1,63}$`)

var apnWait = 2 * time.Second

// Пока роутер переподключается, переключение теряется, хотя ответ «OK»: проверяем и повторяем.
func apnUse(h *hilink, id int) error {
	for i := 0; i < 5; i++ {
		if _, err := h.call("/api/dialup/profiles", apnReq{SetDefault: id}); err != nil {
			return err
		}
		time.Sleep(apnWait)
		if _, now, err := apnList(h); err == nil && now == id {
			return nil
		}
	}
	return hlMsg("Роутер не переключил точку доступа. Попробуйте ещё раз")
}

func apnMain(h *hilink, a string, f url.Values) (M, error) {
	l, cur, err := apnList(h)
	if err != nil {
		return nil, err
	}
	id, _ := strconv.Atoi(f.Get("id"))
	var p *apn
	for i := range l {
		if l[i].Index == id {
			p = &l[i]
		}
	}
	switch a {
	case "apn":
		o := []any{}
		for _, p := range l {
			o = append(o, M{"id": p.Index, "name": p.Name, "apn": p.ApnName, "user": p.Username, "auth": p.AuthMode, "ip": p.IPType, "ro": p.ReadOnly != 0})
		}
		return M{"list": o, "cur": cur}, nil
	case "apnuse":
		if p == nil {
			return nil, hlMsg("Точка доступа не найдена")
		}
		err = apnUse(h, id)
	case "apndel":
		if p == nil || p.ReadOnly != 0 {
			return nil, hlMsg("Эту точку доступа удалить нельзя")
		}
		if id == cur {
			return nil, hlMsg("Она сейчас используется. Сначала выберите другую")
		}
		_, err = h.call("/api/dialup/profiles", apnReq{Delete: id})
	case "apnadd":
		b := apnBody{IsValid: 1, ApnIsStatic: 1, DialupNum: "*99#", Name: strings.TrimSpace(f.Get("name")), ApnName: strings.TrimSpace(f.Get("apn")), Username: f.Get("user"), Password: f.Get("pass")}
		b.AuthMode, _ = strconv.Atoi(f.Get("auth"))
		b.IPType, _ = strconv.Atoi(f.Get("ip"))
		if !apnRe.MatchString(b.ApnName) {
			return nil, hlMsg("Точка доступа: латиница, цифры, точка и дефис")
		}
		if b.Name == "" {
			b.Name = b.ApnName[:min(20, len(b.ApnName))]
		}
		ascii := func(s string) bool { return strings.IndexFunc(s, func(r rune) bool { return r < 32 || r > 126 }) < 0 }
		if len(b.Name) > 20 || !ascii(b.Name) {
			return nil, hlMsg("Название: латиница, до 20 символов")
		}
		if len(b.Username) > 32 || len(b.Password) > 32 || !ascii(b.Username+b.Password) {
			return nil, hlMsg("Логин и пароль: латиница, до 32 символов")
		}
		if b.AuthMode < 0 || b.AuthMode > 2 || b.IPType < 0 || b.IPType > 2 {
			return nil, hlMsg("Неверная настройка")
		}
		for _, o := range l {
			if o.Name == b.Name {
				return nil, hlMsg("Точка доступа с таким названием уже есть")
			}
		}
		r := apnReq{Modify: 1}
		r.Profile = &struct {
			Index string
			apnBody
		}{"", b}
		if _, err = h.call("/api/dialup/profiles", r); err == nil {
			// заводская программа сразу переключается на новую точку: возвращаем прежнюю
			time.Sleep(apnWait)
			if _, now, e := apnList(h); e == nil && now != cur && cur > 0 {
				err = apnUse(h, cur)
			}
		}
	}
	if err != nil {
		return nil, err
	}
	return M{"ok": 1}, nil
}

type antReq struct {
	XMLName xml.Name `xml:"request"`
	Type    int      `xml:"antenna_type"`
}

func antenna(h *hilink, a string, f url.Values) (M, error) {
	if a == "antset" {
		t, err := strconv.Atoi(f.Get("type"))
		if err != nil || t < 0 || t > 3 {
			return nil, hlMsg("Неверная настройка антенны")
		}
		if _, err := h.call("/api/device/antenna_settings", antReq{Type: t}); err != nil {
			return nil, err
		}
	}
	b, err := h.call("/api/device/antenna_settings", nil)
	if err != nil {
		return nil, err
	}
	var s struct {
		Type int `xml:"antenna_type"`
		A1   int `xml:"antenna1_status"`
		A2   int `xml:"antenna2_status"`
	}
	xml.Unmarshal(b, &s)
	if b, err = h.call("/api/device/antenna_status", nil); err != nil {
		return nil, err
	}
	xml.Unmarshal(b, &s)
	return M{"type": s.Type, "ext": []int{s.A1, s.A2}}, nil
}

type stockAuto struct {
	XMLName xml.Name `xml:"request"`
	Auto    int      `xml:"auto_update"`
	UI      int      `xml:"ui_download"`
}

type stockForce struct {
	XMLName xml.Name `xml:"request"`
	Days    int      `xml:"autoUpdateInterval"`
	Force   int      `xml:"server_force_enable"`
}

// Обновление заводской прошивки: само (auto) и по команде сервера (force). -1 — прошивка такой настройки не знает.
func stockUpd(h *hilink, a string, f url.Values) (M, error) {
	read := func() (auto, force, days int, err error) {
		s := struct {
			Auto  string `xml:"auto_update"`
			Force string `xml:"server_force_enable"`
			Days  string `xml:"autoUpdateInterval"`
		}{}
		var miss error
		for _, p := range []string{"autoupdate-config", "configuration"} {
			b, e := h.call("/api/online-update/"+p, nil)
			if c, ok := e.(hlErr); ok && (c == 100002 || c == 100006) { // такого запроса в этой прошивке нет
				miss = e
				continue
			} else if e != nil {
				return 0, 0, 0, e
			}
			if e = xml.Unmarshal(b, &s); e != nil {
				return 0, 0, 0, hlMsg("Не удалось прочитать настройки обновления")
			}
		}
		bit := func(v string) int {
			if v != "0" && v != "1" {
				return -1
			}
			return int(v[0] - '0')
		}
		auto, force = bit(s.Auto), bit(s.Force)
		if days, e := strconv.Atoi(s.Days); e == nil && (auto >= 0 || force >= 0) {
			return auto, force, days, nil
		}
		if auto < 0 {
			if miss == nil {
				return 0, 0, 0, hlMsg("Не удалось прочитать настройки обновления")
			}
			return 0, 0, 0, hlMsg("Эта прошивка не даёт менять настройки обновления")
		}
		return auto, -1, 0, nil // без срока вторую настройку не записать
	}
	auto, force, days, err := read()
	if err != nil {
		return nil, err
	}
	if a == "stockset" {
		want := map[string]int{}
		for _, k := range []string{"auto", "force"} {
			switch v := f.Get(k); v {
			case "":
			case "0", "1":
				want[k] = int(v[0] - '0')
			default:
				return nil, hlMsg("Неверная настройка")
			}
		}
		if v, ok := want["auto"]; ok && auto >= 0 && v != auto {
			if _, err = h.call("/api/online-update/autoupdate-config", stockAuto{Auto: v}); err != nil {
				return nil, err
			}
		}
		if v, ok := want["force"]; ok && force >= 0 && v != force {
			if _, err = h.call("/api/online-update/configuration", stockForce{Days: days, Force: v}); err != nil {
				return nil, err
			}
		}
		if auto, force, _, err = read(); err != nil {
			return nil, err
		}
		if v, ok := want["auto"]; ok && auto >= 0 && v != auto {
			return nil, hlMsg("Роутер не сохранил настройку обновления")
		}
		if v, ok := want["force"]; ok && force >= 0 && v != force {
			return nil, hlMsg("Роутер не сохранил настройку обновления")
		}
	}
	return M{"auto": auto, "force": force}, nil
}

func modemMain(a string, f url.Values) {
	if _, err := os.Stat(hlPass); err != nil {
		out(M{"login": 1})
		return
	}
	var h hilink
	var r M
	var err error
	switch a {
	case "ussd":
		r, err = ussdSend(&h, f)
	case "ussdend":
		_, err = h.call("/api/ussd/release", nil)
		r = M{"ok": 1}
	case "apn", "apnuse", "apndel", "apnadd":
		r, err = apnMain(&h, a, f)
	case "ant", "antset":
		r, err = antenna(&h, a, f)
	case "stock", "stockset":
		r, err = stockUpd(&h, a, f)
	case "dhcp", "dhcpset":
		r, err = dhcpMain(&h, a, f)
	case "wifi", "wifiset", "wifioff":
		r, err = wifiMain(&h, a, f)
	default:
		fail("Неизвестная команда")
	}
	if err != nil {
		if _, e := os.Stat(hlPass); e != nil {
			out(M{"login": 1, "msg": err.Error()})
			return
		}
		fail(err.Error())
	}
	out(r)
}
