package main

import (
	"crypto/ed25519"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Обновление страницы, служб и b315ctl из выпусков на GitHub.
// update.json подписан ключом автора (update.sig), в нём сумма архива b315-router.tgz.

//go:embed update.pub
var updPub string

var (
	updURL  = "https://github.com/snegkin/b315-toolbox/releases"
	verFile = "/online/b315/version"
	updVia  = vpnUp
)

type release struct {
	V     string `json:"v"`
	Min   string `json:"min"` // с более старой версии кнопкой не обновиться: нужен установщик
	Sum   string `json:"sha256"`
	Size  int64  `json:"size"`
	Notes string `json:"notes"`
	Log   string `json:"log"` // последние разделы CHANGELOG.md
	LogEn string `json:"log_en"`
}

var (
	verRe   = regexp.MustCompile(`^\d{1,4}\.\d{1,4}\.\d{1,4}$`)
	errSign = errors.New("Подпись обновления не подошла. Ничего не изменено")
	errNet  = errors.New("GitHub недоступен. Если у оператора белый список, включите VPN и повторите")
)

func newer(a, b string) bool { // a новее b
	x, y := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < 3 && i < len(x) && i < len(y); i++ {
		m, _ := strconv.Atoi(x[i])
		n, _ := strconv.Atoi(y[i])
		if m != n {
			return m > n
		}
	}
	return false
}

func curVer() string {
	b, _ := os.ReadFile(verFile)
	if v := strings.TrimSpace(string(b)); verRe.MatchString(v) {
		return v
	}
	return "0.0.0"
}

// get — скачать не больше max байт: напрямую, не вышло — через VPN
func get(u string, max int64, limit time.Duration) ([]byte, error) {
	try := func(via bool) ([]byte, error) {
		tr := &http.Transport{ResponseHeaderTimeout: 20 * time.Second, TLSHandshakeTimeout: 15 * time.Second}
		if via {
			tr.Proxy = http.ProxyURL(&url.URL{Scheme: "socks5h", Host: "127.0.0.1:7896"})
		}
		r, err := (&http.Client{Transport: tr, Timeout: limit}).Get(u)
		if err != nil {
			return nil, err
		}
		defer r.Body.Close()
		if r.StatusCode != 200 {
			return nil, fmt.Errorf("ответ %d", r.StatusCode)
		}
		b, err := io.ReadAll(io.LimitReader(r.Body, max+1))
		if err == nil && int64(len(b)) > max {
			err = errors.New("файл больше ожидаемого")
		}
		return b, err
	}
	b, err := try(false)
	if err != nil && updVia() {
		b, err = try(true)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return nil, errNet
	}
	return b, nil
}

func latest() (release, error) {
	var r release
	if u := os.Getenv("B315_UPDATE_URL"); u != "" { // для проверки; подпись нужна всё равно
		updURL = u
	}
	b, err := get(updURL+"/latest/download/update.json", 16384, 40*time.Second)
	if err != nil {
		return r, err
	}
	s, err := get(updURL+"/latest/download/update.sig", 1024, 40*time.Second)
	if err != nil {
		return r, err
	}
	pub, e1 := base64.StdEncoding.DecodeString(strings.TrimSpace(updPub))
	sig, e2 := base64.StdEncoding.DecodeString(strings.TrimSpace(string(s)))
	if e1 != nil || e2 != nil || len(pub) != ed25519.PublicKeySize || !ed25519.Verify(pub, b, sig) {
		return r, errSign
	}
	if json.Unmarshal(b, &r) != nil || !verRe.MatchString(r.V) || !verRe.MatchString(r.Min) || r.Size <= 0 || r.Size > 16<<20 {
		return r, errors.New("Описание обновления повреждено")
	}
	return r, nil
}

func upCheck() (M, error) {
	r, err := latest()
	if err != nil {
		return nil, err
	}
	c := curVer()
	return M{"cur": c, "new": r.V, "newer": newer(r.V, c), "full": newer(r.Min, c), "notes": r.Notes, "log": r.Log, "log_en": r.LogEn}, nil
}

// upGet — скачать и проверить архив, вернуть версию
func upGet(path string) (string, error) {
	r, err := latest()
	if err != nil {
		return "", err
	}
	c := curVer()
	if !newer(r.V, c) { // и защита от подсовывания старого выпуска
		return "", errors.New("Уже установлена последняя версия")
	}
	if newer(r.Min, c) {
		return "", errors.New("Для этого обновления нужен установщик с компьютера")
	}
	b, err := get(updURL+"/download/v"+r.V+"/b315-router.tgz", r.Size, 10*time.Minute)
	if err != nil {
		return "", err
	}
	if h := sha256.Sum256(b); hex.EncodeToString(h[:]) != r.Sum {
		return "", errors.New("Файл обновления повреждён при загрузке. Ничего не изменено")
	}
	if os.WriteFile(path, b, 0600) != nil {
		os.Remove(path)
		return "", errors.New("Не хватило места для обновления")
	}
	return r.V, nil
}

func upgradeMain(a, path string) {
	switch a {
	case "check":
		r, err := upCheck()
		if err != nil {
			r = M{"err": err.Error()}
		}
		out(r)
	case "get": // OK ВЕРСИЯ или ERR причина
		v, err := upGet(path)
		if err != nil {
			fmt.Println("ERR", err)
			os.Exit(1)
		}
		fmt.Println("OK", v)
	}
}
