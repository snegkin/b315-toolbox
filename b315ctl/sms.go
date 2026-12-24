package main

// SMS через заводской API HiLink роутера: вход тем же паролем, что и на заводской странице.

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
)

var (
	hlURL  = or(os.Getenv("HILINK_URL"), "http://"+or(lanIP(), "127.0.0.1")) // через 127.0.0.1 вход проходит, но прав не даёт: ошибка 100003
	hlPass = or(os.Getenv("HILINK_PASS"), "/data/webui/hilink")
	hlSess = or(os.Getenv("HILINK_SESS"), "/var/webui/hilink")
)

// Запрос с чужим адресом в Host заводская программа перенаправляет на свою страницу, поэтому
// подключаемся к 127.0.0.1, а в Host пишем адрес роутера в домашней сети.
var hlHost = lanIP()

func lanIP() string {
	if i, err := net.InterfaceByName("br0"); err == nil {
		l, _ := i.Addrs()
		for _, a := range l {
			if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil {
				return n.IP.String()
			}
		}
	}
	return ""
}

// Сессия хранится между вызовами: лишние входы заводская страница считает попытками подбора.
type hilink struct {
	Cookie string   `json:"cookie"`
	Tokens []string `json:"tokens"`
	Enc    string   `json:"-"` // какие поля запроса зашифрованы
}

func (h *hilink) save() { b, _ := json.Marshal(h); write(hlSess, b) }

func (h *hilink) take(r *http.Response) {
	for _, c := range r.Cookies() {
		if c.Name == "SessionID" {
			h.Cookie = c.Name + "=" + c.Value
		}
	}
	if a := r.Header.Get("__RequestVerificationTokenone"); a != "" {
		h.Tokens = []string{a}
		if b := r.Header.Get("__RequestVerificationTokentwo"); b != "" {
			h.Tokens = append(h.Tokens, b)
		}
	} else if a := r.Header.Get("__RequestVerificationToken"); a != "" {
		h.Tokens = append(h.Tokens, strings.Split(a, "#")...)
	}
}

func (h *hilink) do(path string, body any) ([]byte, error) {
	method, rd := "GET", io.Reader(nil)
	if body != nil {
		b, err := xml.Marshal(body)
		if err != nil {
			return nil, err
		}
		method, rd = "POST", bytes.NewReader(append([]byte(xml.Header), b...))
	}
	r, err := http.NewRequest(method, hlURL+path, rd)
	if err != nil {
		return nil, err
	}
	if hlHost != "" {
		r.Host = hlHost
	}
	if h.Cookie != "" {
		r.Header.Set("Cookie", h.Cookie)
	}
	if body != nil {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded; charset=UTF-8")
		if len(h.Tokens) > 0 {
			r.Header.Set("__RequestVerificationToken", h.Tokens[0])
			h.Tokens = h.Tokens[1:]
		}
		if h.Enc != "" {
			r.Header.Set("part_encrypt_transmit", h.Enc)
		}
	}
	c := client(false, 15*time.Second)
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, err := c.Do(r)
	if err != nil {
		return nil, fmt.Errorf("заводская программа роутера не отвечает")
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("заводская страница ответила непонятно (код %d)", res.StatusCode)
	}
	h.take(res)
	b, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	var e struct {
		XMLName xml.Name
		Code    int `xml:"code"`
	}
	if xml.Unmarshal(b, &e) == nil && e.XMLName.Local == "error" {
		return nil, hlErr(e.Code)
	}
	return b, nil
}

type hlErr int

func (e hlErr) Error() string {
	switch e {
	case 108001, 108002, 108006:
		return "Пароль заводской страницы не подошёл"
	case 108003:
		return "На заводской странице уже кто-то вошёл. Выйдите из неё и повторите"
	case 108007:
		return "Слишком много попыток входа. Подождите минуту"
	case 113004, 113114, 100004:
		return "Модем занят, повторите через несколько секунд"
	}
	return fmt.Sprintf("Роутер вернул ошибку %d", int(e))
}

func (h *hilink) fresh() error {
	*h = hilink{}
	b, err := h.do("/api/webserver/SesTokInfo", nil)
	if err != nil {
		return err
	}
	var s struct{ SesInfo, TokInfo string }
	if err := xml.Unmarshal(b, &s); err != nil {
		return err
	}
	h.Cookie, h.Tokens = strings.TrimPrefix(s.SesInfo, "Set-Cookie:"), []string{s.TokInfo}
	if !strings.Contains(h.Cookie, "=") {
		h.Cookie = "SessionID=" + h.Cookie
	}
	return nil
}

func hash64(s string) string {
	d := sha256.Sum256([]byte(s))
	return base64.StdEncoding.EncodeToString([]byte(hex.EncodeToString(d[:])))
}

type loginReq struct {
	XMLName  xml.Name `xml:"request"`
	Username string
	Password string
	Type     int `xml:"password_type"`
}

func (h *hilink) login(pass string) error {
	if err := h.fresh(); err != nil {
		return err
	}
	_, err := h.do("/api/user/login", loginReq{Username: "admin", Type: 4,
		Password: hash64("admin" + hash64(pass) + h.Tokens[0])})
	if err == nil {
		h.save()
	}
	return err
}

// call — запрос с сохранённой сессией; истекла — один повторный вход
func (h *hilink) call(path string, body any) ([]byte, error) {
	if h.Cookie == "" {
		if b, err := os.ReadFile(hlSess); err == nil {
			json.Unmarshal(b, h)
		}
	}
	defer func() { h.save() }()
	var err error
	if h.Cookie != "" && (body == nil || len(h.Tokens) > 0) {
		var b []byte
		b, err = h.do(path, body)
		if c, ok := err.(hlErr); !ok || c != 100003 && (c < 125001 || c > 125003) {
			return b, err
		}
	}
	p, e := os.ReadFile(hlPass)
	if e != nil {
		return nil, fmt.Errorf("Введите пароль заводской страницы")
	}
	if err = h.login(string(p)); err != nil {
		if c, ok := err.(hlErr); ok && (c == 108001 || c == 108002 || c == 108006) {
			os.Remove(hlPass) // не повторять неверный пароль: заводская страница закроет вход
		}
		return nil, err
	}
	return h.do(path, body)
}

type smsListReq struct {
	XMLName                                                             xml.Name `xml:"request"`
	PageIndex, ReadCount, BoxType, SortType, Ascending, UnreadPreferred int
}

type sms struct {
	Smstat, Index, SmsType int
	Phone, Content, Date   string
}

func smsList(f url.Values) {
	box, _ := strconv.Atoi(or(f.Get("box"), "1"))
	page, _ := strconv.Atoi(or(f.Get("page"), "1"))
	if box < 1 || box > 3 || page < 1 || page > 50 {
		fail("Неверный запрос")
	}
	if _, err := os.Stat(hlPass); err != nil {
		out(M{"login": 1})
		return
	}
	var h hilink
	b, err := h.call("/api/sms/sms-list", smsListReq{PageIndex: page, ReadCount: 20, BoxType: box, UnreadPreferred: 0})
	if err != nil {
		if _, e := os.Stat(hlPass); e != nil {
			out(M{"login": 1, "msg": err.Error()})
			return
		}
		fail(err.Error())
	}
	var r struct {
		Count int
		M     []sms `xml:"Messages>Message"`
	}
	if xml.Unmarshal(b, &r) != nil {
		fail("Не удалось прочитать сообщения")
	}
	l := []any{}
	for _, m := range r.M {
		if m.SmsType == 7 || m.SmsType == 8 {
			m.Content = map[int]string{7: "Отчёт: доставлено", 8: "Отчёт: не доставлено"}[m.SmsType]
		}
		l = append(l, M{"id": m.Index, "unread": m.Smstat == 0 && box == 1, "phone": m.Phone, "text": m.Content, "date": m.Date})
	}
	out(M{"list": l, "count": r.Count, "page": page, "box": box})
}

type smsSendReq struct {
	XMLName  xml.Name `xml:"request"`
	Index    int
	Phones   []string `xml:"Phones>Phone"`
	Sca      string
	Content  string
	Length   int
	Reserved int
	Date     string
}

type smsIndexReq struct {
	XMLName xml.Name `xml:"request"`
	Index   []int
}

var phoneRe = regexp.MustCompile(`^\+?[0-9]{2,20}$`)

const gsm7 = "@£$¥èéùìòÇ\nØø\rÅåΔ_ΦΓΛΩΠΨΣΘΞÆæßÉ !\"#¤%&'()*+,-./0123456789:;<=>?¡ABCDEFGHIJKLMNOPQRSTUVWXYZÄÖÑÜ§¿abcdefghijklmnopqrstuvwxyzäöñüà^{}\\[~]|€"

func smsSend(f url.Values) {
	ph := strings.NewReplacer(" ", "", "-", "", "(", "", ")", "").Replace(f.Get("phone"))
	txt := strings.ReplaceAll(f.Get("text"), "\r\n", "\n")
	if !phoneRe.MatchString(ph) {
		fail("Неверный номер")
	}
	n := len(utf16.Encode([]rune(txt)))
	if strings.TrimSpace(txt) == "" || n > 600 {
		fail("Текст: от 1 до 600 знаков")
	}
	mode := 1 // 7 бит
	for _, r := range txt {
		if !strings.ContainsRune(gsm7, r) {
			mode = 0 // UCS-2
			break
		}
	}
	var h hilink
	if _, err := h.call("/api/sms/send-sms", smsSendReq{Index: -1, Phones: []string{ph}, Content: txt, Length: n, Reserved: mode,
		Date: time.Now().Format("2006-01-02 15:04:05")}); err != nil {
		fail(err.Error())
	}
	for i := 0; i < 20; i++ {
		time.Sleep(time.Second)
		b, err := h.call("/api/sms/send-status", nil)
		var s struct{ Phone, SucPhone, FailPhone string }
		if err != nil || xml.Unmarshal(b, &s) != nil || s.Phone != "" {
			continue
		}
		if s.FailPhone != "" {
			fail("Сообщение не отправлено. Проверьте номер и баланс")
		}
		if s.SucPhone != "" {
			out(M{"ok": 1})
			return
		}
	}
	fail("Роутер не подтвердил отправку. Проверьте папку «Отправленные»")
}

func smsIndex(path string, f url.Values) {
	id, err := strconv.Atoi(f.Get("id"))
	if err != nil || id < 0 {
		fail("Сообщение не найдено")
	}
	var h hilink
	if _, err := h.call(path, smsIndexReq{Index: []int{id}}); err != nil {
		fail(err.Error())
	}
	out(M{"ok": 1})
}

// auth — подходит ли заводской пароль. Подошёл: запоминаем его для SMS, APN и антенн.
// bad — точно неверный; busy — заводская программа не ответила или временно не принимает вход.
func auth(p string) M {
	if p == "" || len(p) > 128 {
		return M{"bad": 1}
	}
	var h hilink
	err := h.login(p)
	if c, ok := err.(hlErr); ok && (c == 108001 || c == 108002 || c == 108006) {
		return M{"bad": 1}
	}
	if err != nil {
		return M{"busy": err.Error()}
	}
	if b, e := os.ReadFile(hlPass); (e != nil || string(b) != p) && write(hlPass, []byte(p)) != nil {
		return M{"busy": "Не удалось сохранить пароль"}
	}
	return M{"ok": 1}
}

func smsMain(a string, f url.Values) {
	switch a {
	case "list":
		smsList(f)
	case "send":
		smsSend(f)
	case "del":
		smsIndex("/api/sms/delete-sms", f)
	case "read":
		smsIndex("/api/sms/set-read", f)
	case "auth":
		out(auth(f.Get("pass")))
	default:
		fail("Неизвестная команда")
	}
}
