package main

// Подготовка роутера с заводской прошивкой: файлы загружаются через обычное обновление заводской страницы.
// Сами прошивки в архив не входят, пользователь кладёт их в папку firmware.

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type firmware struct{ sum, title string }

var (
	// переходная прошивка: её принимает заводская страница своей версии оператора
	bridges = map[string]firmware{
		"143":  {"57d68d316bb3018b70fc48266667b2aaefe4852217cb7cfb9190efb8d0b474a1", "B315s-22_Update_21.333.01.00.00_M_A_01.10_for_.143.bin"},
		"983":  {"396e56bd65b56eb200023b5f72eedbdbb519396b8afaca2f17b222829d081404", "B315s-22_Update_21.333.01.00.00_M_A_01.10_for_.983.bin"},
		"1096": {"469201126fea878b2e208a4df61f3ab0784eec1e945e28d3d595cbaa0ad30a9f", "B315s-22_Update_21.333.01.00.00_M_A_01.10_for_.1096.bin"},
	}
	modFirmware = firmware{"57333b3cc39a3d90b7399bbfe3846a3334c9368dad721510d3b5dccbd64a82f0", "B315s-22_Update_21.333.01.00.00_M_AT_04.10.bin"}
	modWeb      = firmware{"48d2adfbc4d21e436380ef852894be5ee9716c98c44b695105a2d61c5844ad8e", "B315s-22_Update_WEBUI_21.313.05.00.00_Mod1.7.bin"}
	versionRe   = regexp.MustCompile(`^21\.(\d+)\.\d+\.\d+\.(\d+)$`)
)

const modVersion = "21.333.01.00.00"

// bridgeFor — переходная прошивка для заводской версии, либо причина отказа
func bridgeFor(v string) (firmware, error) {
	m := versionRe.FindStringSubmatch(v)
	if m == nil {
		return firmware{}, fmt.Errorf(T("версия прошивки %q незнакома"), v)
	}
	if n, _ := strconv.Atoi(m[1]); n < 318 {
		return firmware{}, fmt.Errorf(T("прошивку %s нельзя сменить через заводскую страницу, нужен другой способ (см. тему B315 на 4PDA)"), v)
	}
	b, ok := bridges[m[2]]
	if !ok {
		return b, fmt.Errorf(T("для версии оператора .%s нет переходной прошивки (есть .143, .983 и .1096)"), m[2])
	}
	return b, nil
}

// find — файл с нужной суммой в папке firmware; имя не важно
func (f firmware) find() (string, error) {
	dir := filepath.Join(filepath.Dir(filesDir()), "firmware")
	var res string
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || res != "" || !strings.EqualFold(filepath.Ext(p), ".bin") {
			return nil
		}
		if h, err := os.Open(p); err == nil {
			if s, err := fileSum(h); err == nil && s == f.sum {
				res = p
			}
			h.Close()
		}
		return nil
	})
	if res == "" {
		return "", fmt.Errorf(T("в папке %s нет файла %s (или он повреждён)"), dir, f.title)
	}
	return res, nil
}

type stock struct {
	base, cookie string
	tokens       []string
	c            *http.Client
}

func newStock(host string) *stock {
	return &stock{base: "http://" + host, c: &http.Client{Timeout: 15 * time.Second}}
}

func (s *stock) take(r *http.Response) {
	for _, c := range r.Cookies() {
		if c.Name == "SessionID" {
			s.cookie = "SessionID=" + c.Value
		}
	}
	if a := r.Header.Get("__RequestVerificationTokenone"); a != "" {
		s.tokens = []string{a}
		if b := r.Header.Get("__RequestVerificationTokentwo"); b != "" {
			s.tokens = append(s.tokens, b)
		}
	} else if a := r.Header.Get("__RequestVerificationToken"); a != "" {
		s.tokens = append(s.tokens, strings.Split(a, "#")...)
	}
}

func (s *stock) call(path, body string, out any) error {
	m := "GET"
	if body != "" {
		m = "POST"
	}
	q, err := http.NewRequest(m, s.base+path, strings.NewReader(body))
	if err != nil {
		return err
	}
	q.Header.Set("Cookie", s.cookie)
	if body != "" && len(s.tokens) > 0 {
		q.Header.Set("__RequestVerificationToken", s.tokens[0])
		s.tokens = s.tokens[1:]
	}
	r, err := s.c.Do(q)
	if err != nil {
		return err
	}
	defer r.Body.Close()
	s.take(r)
	b, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	var e struct {
		XMLName xml.Name
		Code    int `xml:"code"`
	}
	if xml.Unmarshal(b, &e) != nil {
		return errors.New(T("заводская страница ответила непонятно"))
	}
	switch {
	case e.XMLName.Local != "error":
	case e.Code == 108001 || e.Code == 108002 || e.Code == 108006:
		return errAuth
	case e.Code == 108007:
		return errors.New(T("слишком много попыток входа, подождите минуту"))
	case e.Code == 108003:
		return errors.New(T("на заводской странице уже кто-то вошёл, выйдите из неё"))
	default:
		return fmt.Errorf(T("роутер вернул ошибку %d"), e.Code)
	}
	if out != nil {
		return xml.Unmarshal(b, out)
	}
	return nil
}

func b64hash(s string) string {
	d := sha256.Sum256([]byte(s))
	return base64.StdEncoding.EncodeToString([]byte(hex.EncodeToString(d[:])))
}

func (s *stock) login(pass string) error {
	s.cookie, s.tokens = "", nil
	var t struct{ SesInfo, TokInfo string }
	if err := s.call("/api/webserver/SesTokInfo", "", &t); err != nil {
		return err
	}
	s.cookie, s.tokens = strings.TrimPrefix(t.SesInfo, "Set-Cookie:"), []string{t.TokInfo}
	if !strings.Contains(s.cookie, "=") {
		s.cookie = "SessionID=" + s.cookie
	}
	var l struct {
		Type string `xml:"password_type"`
	}
	if err := s.call("/api/user/state-login", "", &l); err != nil {
		return err
	}
	p := base64.StdEncoding.EncodeToString([]byte(pass))
	if l.Type == "4" {
		p = b64hash("admin" + b64hash(pass) + s.tokens[0])
	}
	return s.call("/api/user/login", xml.Header+"<request><Username>admin</Username><Password>"+p+"</Password><password_type>"+or(l.Type, "0")+"</password_type></request>", nil)
}

func (s *stock) version() (model, soft string, err error) {
	var d struct{ DeviceName, SoftwareVersion string }
	err = s.call("/api/device/information", "", &d)
	return d.DeviceName, d.SoftwareVersion, err
}

// upload — то же, что кнопка «Обновить» на заводской странице
func (s *stock) upload(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	if len(s.tokens) == 0 {
		return errors.New(T("нет ключа для загрузки, повторите вход"))
	}
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	w.WriteField("csrf_token", "csrf:"+s.tokens[0])
	s.tokens = s.tokens[1:]
	name := filepath.Base(path)
	w.WriteField("cur_path", "OU:"+name)
	if _, err = w.CreateFormFile("uploadfile", name); err != nil {
		return err
	}
	head := append([]byte(nil), b.Bytes()...)
	tail := "\r\n--" + w.Boundary() + "--\r\n"
	q, err := http.NewRequest("POST", s.base+"/api/filemanager/upload", io.MultiReader(bytes.NewReader(head), &progress{r: f, size: st.Size()}, strings.NewReader(tail)))
	if err != nil {
		return err
	}
	q.ContentLength = int64(len(head)) + st.Size() + int64(len(tail))
	q.Header.Set("Content-Type", w.FormDataContentType())
	q.Header.Set("Cookie", s.cookie)
	r, err := (&http.Client{Timeout: 15 * time.Minute}).Do(q)
	out("\n")
	if err != nil {
		return err
	}
	defer r.Body.Close()
	a, _ := io.ReadAll(io.LimitReader(r.Body, 1<<16))
	if !strings.Contains(strings.ToLower(string(a)), "ok") {
		return errors.New(T("заводская страница не приняла файл, прошивка роутера не изменилась"))
	}
	return nil
}

type progress struct {
	r                 io.Reader
	size, done, shown int64
}

func (p *progress) Read(b []byte) (int, error) {
	n, err := p.r.Read(b)
	p.done += int64(n)
	job.tick(float64(p.done) / float64(max(p.size, 1)))
	if x := p.done * 100 / max(p.size, 1); n > 0 && x != p.shown {
		p.shown = x
		say("\r  передаю прошивку: %d%% ", x)
	}
	return n, err
}

var tick = 5 * time.Second

// waitUpdate — роутер записывает прошивку, перезагружается и снова отвечает
func (s *stock) waitUpdate() error {
	job.stage(T("роутер записывает прошивку и перезагружается"), 30, 100, false)
	say("  Роутер записывает прошивку. Не выключайте его и не закрывайте программу, это займёт до 10 минут.\n")
	say("  Если компьютер подключён по Wi-Fi, после перезагрузки подключитесь к роутеру снова.\n")
	down := false
	for end := time.Now().Add(180 * tick); time.Now().Before(end); time.Sleep(tick) {
		c, err := net.DialTimeout("tcp", strings.TrimPrefix(s.base, "http://")+portOf(s.base), tick)
		if err != nil {
			down = true
			continue
		}
		c.Close()
		if down {
			time.Sleep(4 * tick) // даём службам запуститься
			return nil
		}
		var n struct{ OnlineUpdateStatus int }
		if s.call("/api/monitoring/check-notifications", "", &n) == nil {
			switch n.OnlineUpdateStatus {
			case 20, 70, 80:
				return errors.New(T("роутер отклонил прошивку и остался на прежней"))
			}
		}
	}
	return errors.New(T("роутер не перезагрузился за отведённое время. Не выключайте его ещё 10 минут, затем запустите программу снова"))
}

func portOf(base string) string {
	if strings.Count(base, ":") > 1 {
		return ""
	}
	return ":80"
}

func telnetOpen(host string) bool {
	c, err := net.DialTimeout("tcp", net.JoinHostPort(host, telnetPort), 3*time.Second)
	if err == nil {
		c.Close()
	}
	return err == nil
}

// signIn — вход на заводскую страницу; не больше трёх попыток, чтобы роутер не закрыл вход
func (s *stock) signIn(pass *string) error {
	for i := 0; ; i++ {
		if *pass == "" {
			*pass = askPass(T("Пароль заводской страницы (http://192.168.8.1, логин admin): "))
		}
		err := s.login(*pass)
		if !errors.Is(err, errAuth) || i == 2 {
			return err
		}
		say("Пароль не подошёл.\n")
		*pass = ""
	}
}

// unlock — от заводской прошивки до модифицированной. Каждый запуск продолжает с того места, где роутер сейчас.
func unlock(host string) error {
	s, pass := newStock(host), ""
	if err := s.signIn(&pass); err != nil {
		return err
	}
	model, soft, err := s.version()
	if err != nil {
		return err
	}
	say("Роутер: %s, прошивка %s\n", model, soft)
	if model != "B315s-22" {
		return fmt.Errorf(T("модель %q не поддерживается, только B315s-22"), model)
	}
	var steps []firmware
	if soft != modVersion {
		b, err := bridgeFor(soft)
		if err != nil {
			return err
		}
		steps = append(steps, b)
	}
	if !telnetOpen(host) {
		steps = append(steps, modFirmware)
	}
	steps = append(steps, modWeb)
	files := make([]string, len(steps))
	for i, x := range steps { // сначала убедиться, что на месте все файлы
		if files[i], err = x.find(); err != nil {
			return err
		}
	}
	say("\nБудут записаны по очереди:\n")
	for _, x := range steps {
		out(" - " + x.title + "\n")
	}
	say("\nПрошивка роутера изменится, гарантия пропадёт. Если во время записи отключится питание, роутер может перестать загружаться.\n")
	say("Этот способ собран по инструкциям с 4PDA и ещё не проверен автором программы на заводском роутере.\n")
	if a := ask(T("Напишите ДА, чтобы продолжить: ")); a != "ДА" && a != "YES" {
		return errors.New(T("отменено, роутер не изменён"))
	}
	job.plan(len(steps), int64(len(steps)))
	for i, x := range steps {
		out("\n")
		job.next(x.title, 1)
		if i > 0 {
			if err := s.signIn(&pass); err != nil {
				return err
			}
		}
		job.stage(T("передаю прошивку"), 0, 30, true)
		if err := s.upload(files[i]); err != nil {
			return err
		}
		if err := s.waitUpdate(); err != nil {
			return err
		}
		say("  Готово\n")
	}
	return nil
}
