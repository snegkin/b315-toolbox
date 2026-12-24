package main

import (
	"compress/gzip"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// Большие программы (AdGuard, Samba, Entware, xray, sing-box) прямо с роутера.
// Первая строка parts.txt — выпуск, к которому приложены файлы, дальше: имя файл sha256 размер КБ_после_распаковки.
// Суммы вшиты в b315ctl, а он сам приходит с подписью, поэтому отдельная подпись не нужна.

//go:embed parts.txt
var partsTxt string

type partFile struct {
	name, file, sum string
	size, full      int64 // байт в архиве, КБ после распаковки
}

func partList() (tag string, l []partFile) {
	for i, s := range strings.Split(strings.TrimSpace(partsTxt), "\n") {
		if i == 0 {
			tag = strings.TrimSpace(s)
			continue
		}
		if f := strings.Fields(s); len(f) == 5 {
			n, _ := strconv.ParseInt(f[3], 10, 64)
			k, _ := strconv.ParseInt(f[4], 10, 64)
			l = append(l, partFile{f[0], f[1], f[2], n, k})
		}
	}
	return
}

var (
	partPause = 2 * time.Second
	partIdle  = 40 * time.Second // столько ждём следующую порцию данных
)

// fetcher — загрузка, которая после обрыва продолжается с того же места: напрямую, а не вышло — через VPN
type fetcher struct {
	url      string
	at, size int64
	via      bool
	fails    int
	body     io.ReadCloser
	timer    *time.Timer
	step     func(int64)
}

func (s *fetcher) open() error {
	tr := &http.Transport{ResponseHeaderTimeout: 20 * time.Second, TLSHandshakeTimeout: 15 * time.Second, DisableKeepAlives: true}
	if s.via {
		tr.Proxy = http.ProxyURL(&url.URL{Scheme: "socks5h", Host: "127.0.0.1:7896"})
	}
	q, err := http.NewRequest("GET", s.url, nil)
	if err != nil {
		return err
	}
	if s.at > 0 {
		q.Header.Set("Range", fmt.Sprintf("bytes=%d-", s.at))
	}
	r, err := (&http.Client{Transport: tr}).Do(q)
	if err != nil {
		return err
	}
	if s.at > 0 && r.StatusCode == 200 { // сервер не умеет продолжать: пропускаем уже полученное
		t := time.AfterFunc(5*time.Minute, func() { r.Body.Close() })
		_, err = io.CopyN(io.Discard, r.Body, s.at)
		t.Stop()
	} else if r.StatusCode != 200 && (s.at == 0 || r.StatusCode != 206) {
		err = fmt.Errorf("ответ %d", r.StatusCode)
	}
	if err != nil {
		r.Body.Close()
		return err
	}
	s.body = r.Body
	s.timer = time.AfterFunc(partIdle, func() { r.Body.Close() })
	return nil
}

func (s *fetcher) close() {
	if s.body != nil {
		s.timer.Stop()
		s.body.Close()
		s.body = nil
	}
}

func (s *fetcher) Read(p []byte) (int, error) {
	for s.at < s.size {
		var err error
		if s.body == nil {
			err = s.open()
		}
		if err == nil {
			if int64(len(p)) > s.size-s.at {
				p = p[:s.size-s.at]
			}
			var n int
			n, err = s.body.Read(p)
			if n > 0 {
				s.timer.Reset(partIdle)
				s.at += int64(n)
				s.fails = 0
				s.step(s.at)
				return n, nil
			}
			if err == nil {
				continue
			}
		}
		s.close()
		fmt.Fprintln(os.Stderr, err)
		if s.fails++; s.fails >= 6 {
			return 0, errNet
		}
		if s.via || updVia() {
			s.via = !s.via
		}
		time.Sleep(partPause)
	}
	return 0, io.EOF
}

// partGet — скачать программу в path; .gz сразу распаковывается. Возвращает SHA-256 записанного файла
func partGet(name, path string, step func(pct int)) (string, error) {
	tag, l := partList()
	for _, p := range l {
		if p.name != name {
			continue
		}
		last := -1
		s := &fetcher{url: updURL + "/download/v" + tag + "/" + p.file, size: p.size, step: func(n int64) {
			if k := int(n * 100 / p.size); k != last {
				last = k
				step(k)
			}
		}}
		defer s.close()
		in, all := sha256.New(), sha256.New()
		src := io.Reader(io.TeeReader(s, in))
		f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
		if err != nil {
			return "", errors.New("Не удалось создать файл")
		}
		var werr error
		w := io.MultiWriter(writer(func(b []byte) (int, error) {
			n, err := f.Write(b)
			werr = err
			return n, err
		}), all)
		if strings.HasSuffix(p.file, ".gz") {
			var z *gzip.Reader
			if z, err = gzip.NewReader(src); err == nil {
				var n int64
				if n, err = io.Copy(w, io.LimitReader(z, p.full<<10+1)); err == nil && n > p.full<<10 {
					err = errors.New("файл больше ожидаемого")
				}
				if err == nil {
					_, err = io.Copy(io.Discard, src)
				}
			}
		} else {
			_, err = io.Copy(w, src)
		}
		if e := f.Close(); werr == nil {
			werr = e
		}
		switch {
		case werr != nil:
			err = errors.New("Не хватило места")
		case errors.Is(err, errNet):
			err = errNet
		case err != nil || hex.EncodeToString(in.Sum(nil)) != p.sum:
			err = errors.New("Файл повреждён при загрузке. Ничего не установлено")
		}
		if err != nil {
			os.Remove(path)
			return "", err
		}
		return hex.EncodeToString(all.Sum(nil)), nil
	}
	return "", errors.New("Неизвестная программа")
}

type writer func([]byte) (int, error)

func (w writer) Write(b []byte) (int, error) { return w(b) }

func partMain(a []string) {
	if u := os.Getenv("B315_UPDATE_URL"); u != "" { // для проверки; суммы нужны всё равно
		updURL = u
	}
	_, l := partList()
	switch {
	case len(a) == 1 && a[0] == "list": // для страницы: сколько скачивать, КБ
		m := M{}
		for _, p := range l {
			m[p.name] = p.size >> 10
		}
		out(m)
	case len(a) == 2 && a[0] == "size": // КБ архива и КБ после распаковки
		for _, p := range l {
			if p.name == a[1] {
				fmt.Println(p.size>>10+1, p.full)
			}
		}
	case len(a) == 4 && a[0] == "get": // get ИМЯ ФАЙЛ ФАЙЛ_ДЛЯ_ПРОЦЕНТОВ
		s, err := partGet(a[1], a[2], func(n int) { os.WriteFile(a[3], []byte(strconv.Itoa(n)+"\n"), 0600) })
		if err != nil {
			fmt.Println("ERR", err)
			os.Exit(1)
		}
		fmt.Println("OK", s)
	default:
		os.Exit(2)
	}
}
