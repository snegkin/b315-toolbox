package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Разреженные файлы вместо флешек: раскладку проверяет fsck.fat, запись — mtools
func TestFatFormat(t *testing.T) {
	sizes := []int64{64, 261, 1024, 1907729}
	if os.Getenv("FAT_BIG") != "" { // около минуты
		sizes = append(sizes, 260, 8192, 8193, 16000, 30517, 122880)
	}
	for _, mb := range sizes {
		p := filepath.Join(t.TempDir(), "d")
		f, err := os.Create(p)
		if err != nil {
			t.Fatal(err)
		}
		n := mb<<20 + 512*7
		f.Truncate(n)
		f.WriteAt([]byte("EFI PART"), 512)
		f.WriteAt([]byte("EFI PART"), n-512)
		if mb > 200000 { // 2 ТБ: только расчёт, FAT там полгигабайта
			if l, err := fatPlan(n); err != nil || (uint64(l.clusters)+2)*4 > uint64(l.size)*512 {
				t.Error(mb, l, err)
			}
			f.Close()
			continue
		}
		if err := fatFormat(f, n, 0x12345678, func(int) {}); err != nil {
			t.Fatal(mb, err)
		}
		b := make([]byte, 512)
		f.ReadAt(b, n-512)
		if strings.Trim(string(b), "\x00") != "" {
			t.Error("копия GPT осталась", mb)
		}
		l, _ := fatPlan(n)
		if (uint64(l.clusters)+2)*4 > uint64(l.size)*512 || (l.rsvd+2*l.size)%2048 != 0 {
			t.Error("раскладка", mb, l)
		}
		f.Close()
		if _, err := exec.LookPath("fsck.fat"); err != nil || mb > 40000 {
			continue
		}
		q := filepath.Join(filepath.Dir(p), "part") // fsck.fat смещения не знает
		if o, err := exec.Command("dd", "if="+p, "of="+q, "bs=1M", "skip=1", "conv=sparse").CombinedOutput(); err != nil {
			t.Fatal(string(o))
		}
		if o, err := exec.Command("fsck.fat", "-n", "-v", q).CombinedOutput(); err != nil {
			t.Errorf("%d МБ: %v\n%s", mb, err, o)
		}
		if mb == 1024 {
			if _, err := exec.LookPath("mcopy"); err == nil {
				if o, err := exec.Command("mcopy", "-i", q, "fat.go", "::/проба.txt").CombinedOutput(); err != nil {
					t.Error(string(o))
				}
			}
		}
		os.Remove(q)
		os.Remove(p)
	}
	for _, n := range []int64{0, 32 << 20, 3 << 40} {
		if _, err := fatPlan(n); err == nil {
			t.Error("не отказал", n)
		}
	}
}
