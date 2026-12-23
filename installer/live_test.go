package main

import (
	"bytes"
	"os"
	"testing"
	"time"
)

// Проверка на настоящем роутере: B315_HOST=192.168.8.1 go test -run Live -v .
func TestLive(t *testing.T) {
	h := os.Getenv("B315_HOST")
	if h == "" {
		t.Skip("нет B315_HOST")
	}
	r, err := connect(h, func() string { return os.Getenv("B315_PASS") })
	if err != nil {
		t.Fatal(err)
	}
	r.run("/system/bin/busybox mkdir -p "+up, 5*time.Second)
	for i := 0; i < 8; i++ {
		if err := r.sendOnce(bytes.NewReader(base), int64(len(base)), up+"/t", "x"); err != nil {
			t.Fatal(err)
		}
		sum, _ := fileSum(bytes.NewReader(base))
		if s, err := r.run("/system/bin/busybox sha256sum "+up+"/t", time.Minute); err != nil || s[:64] != sum {
			t.Errorf("%d: %q %v", i, s, err)
		}
	}
	r.run("/system/bin/busybox rm -r "+up, 10*time.Second)
}
