package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"time"
)

type router struct {
	host string
	c    net.Conn
	n    int
}

var telnetPort = "23" // в проверках другой

var errAuth = errors.New(T("пароль не подошёл"))

// read — читать до одной из строк; служебные команды telnet (IAC) отбрасываются
func (r *router) read(t time.Duration, ends ...string) (string, error) {
	var b []byte
	buf := make([]byte, 4096)
	end := time.Now().Add(t)
	for {
		for _, e := range ends {
			if bytes.Contains(b, []byte(e)) {
				return string(b), nil
			}
		}
		r.c.SetReadDeadline(end)
		n, err := r.c.Read(buf)
		for i := 0; i < n; i++ {
			if buf[i] == 255 && i+2 < n {
				i += 2
				continue
			}
			if buf[i] != 0 && buf[i] != '\r' {
				b = append(b, buf[i])
			}
		}
		if err != nil {
			return string(b), errors.New(T("роутер не ответил вовремя"))
		}
	}
}

func connect(host string, pass func() string) (*router, error) {
	c, err := net.DialTimeout("tcp", net.JoinHostPort(host, telnetPort), 6*time.Second)
	if err != nil {
		return nil, err
	}
	r := &router{host: host, c: c}
	s, err := r.read(10*time.Second, "# ", "ogin:")
	if err != nil {
		return nil, err
	}
	if strings.Contains(s, "ogin:") {
		fmt.Fprint(c, "root\n")
		if _, err = r.read(8*time.Second, "assword:"); err != nil {
			return nil, err
		}
		fmt.Fprint(c, pass()+"\n")
		if s, err = r.read(12*time.Second, "# ", "ncorrect"); err != nil {
			return nil, err
		}
		if strings.Contains(s, "ncorrect") {
			c.Close()
			return nil, errAuth
		}
	}
	return r, nil
}

func (r *router) run(cmd string, t time.Duration) (string, error) {
	r.n++
	// метки начала и конца: оболочка перерисовывает длинные строки, эхо команды ненадёжно
	b, m := fmt.Sprintf("B%dGN\n", r.n), fmt.Sprintf("E%dND", r.n)
	fmt.Fprintf(r.c, "echo B%d''GN; %s; echo E%d''ND\n", r.n, cmd, r.n)
	s, err := r.read(t, m+"\n")
	if err != nil {
		return "", err
	}
	_, s, _ = strings.Cut(s, b)
	return strings.TrimSpace(strings.Split(s, m)[0]), nil
}

// step — действие install.sh: последняя строка OK либо ERR с объяснением
func (r *router) step(args string, t time.Duration) (string, error) {
	s, err := r.run("/system/bin/busybox sh "+up+"/install.sh "+args, t)
	if err != nil {
		return s, err
	}
	for _, l := range strings.Split(s, "\n") {
		if e, ok := strings.CutPrefix(strings.TrimSpace(l), "ERR "); ok {
			return s, errors.New(routerMsg(e))
		}
	}
	return s, nil
}

func fileSum(b io.Reader) (string, error) {
	h := sha256.New()
	_, err := io.Copy(h, b)
	return hex.EncodeToString(h.Sum(nil)), err
}

// send — передать файл через busybox nc и сверить сумму
func (r *router) send(src io.ReadSeeker, size int64, dst, title string) (string, error) {
	sum, err := fileSum(src)
	if err != nil {
		return "", err
	}
	for try := 1; ; try++ {
		if err = r.sendOnce(src, size, dst, title); err == nil {
			var got string
			got, err = r.run("/system/bin/busybox sha256sum '"+dst+"'", 3*time.Minute)
			if err == nil && strings.HasPrefix(got, sum) {
				return sum, nil
			}
			if err == nil {
				err = errors.New(T("файл передан с ошибкой"))
			}
		}
		if try == 3 {
			return "", err
		}
	}
}

func (r *router) sendOnce(src io.ReadSeeker, size int64, dst, title string) error {
	src.Seek(0, io.SeekStart)
	if title != "" {
		job.stage(title, 0, 60, true)
	}
	port := strconv.Itoa(20000 + (os.Getpid()+r.n*7)%20000)
	if _, err := r.run("( /system/bin/busybox nc -l -p "+port+" > '"+dst+"' < /dev/null 2>/dev/null & )", 10*time.Second); err != nil {
		return err
	}
	var c net.Conn
	var err error
	for i := 0; i < 20; i++ {
		time.Sleep(300 * time.Millisecond)
		if c, err = net.DialTimeout("tcp", net.JoinHostPort(r.host, port), 3*time.Second); err == nil {
			break
		}
	}
	if err != nil {
		return fmt.Errorf(T("не удалось начать передачу: %w"), err)
	}
	defer c.Close()
	buf := make([]byte, 64<<10)
	var done, shown int64
	for {
		n, e := src.Read(buf)
		if n > 0 {
			c.SetWriteDeadline(time.Now().Add(time.Minute))
			if _, err := c.Write(buf[:n]); err != nil {
				return fmt.Errorf(T("передача прервалась: %w"), err)
			}
			done += int64(n)
			if title != "" {
				job.tick(float64(done) / float64(size))
			}
			if p := done * 100 / size; size > 1<<20 && p != shown {
				shown = p
				out(fmt.Sprintf("\r  %s: %d%% ", title, p))
			}
		}
		if e == io.EOF {
			break
		} else if e != nil {
			return e
		}
	}
	c.(*net.TCPConn).CloseWrite()
	c.SetReadDeadline(time.Now().Add(time.Minute))
	io.Copy(io.Discard, c)
	// nc закрывает свою сторону сразу, а файл дописывает позже: ждём, пока он завершится
	if _, err := r.run("i=0; while /system/bin/busybox pgrep -f 'nc -l -p "+port+"' > /dev/null && [ $i -lt 60 ]; do i=$((i+1)); /system/bin/busybox sleep 1; done", 90*time.Second); err != nil {
		return err
	}
	if size > 1<<20 {
		out(fmt.Sprintf("\r  %s: 100%% \n", title))
	}
	return nil
}
