package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"syscall"
	"time"
)

// Форматирование флешки: таблица MBR, один раздел FAT32 с отступом 1 МБ. Стирает весь диск.
// FAT32 роутер открывает ядром, без ntfs-3g, её понимают Windows, macOS и Linux.

const (
	fatSec   = 512
	fatStart = 2048 // начало раздела, секторов
)

type fatLayout struct {
	total, rsvd, spc, size, clusters uint32 // секторов в разделе, до FAT, в кластере, в одной FAT; кластеров
}

func fatPlan(disk int64) (l fatLayout, err error) {
	n := disk / fatSec
	if n < 64<<20/fatSec {
		return l, errors.New("Флешка меньше 64 МБ")
	}
	if n > 1<<32-1 {
		return l, errors.New("Диск больше 2 ТБ: отформатируйте его на компьютере")
	}
	l.total = uint32(n) - fatStart
	switch mb := n * fatSec >> 20; {
	case mb <= 260:
		l.spc = 1
	case mb <= 8<<10:
		l.spc = 8
	case mb <= 16<<10:
		l.spc = 16
	case mb <= 32<<10:
		l.spc = 32
	default:
		l.spc = 64
	}
	l.rsvd = 32
	d := (256*l.spc + 2) / 2
	l.size = (l.total - l.rsvd + d - 1) / d
	if h := l.rsvd + 2*l.size; h%2048 != 0 { // данные с границы 1 МБ: так флешка пишет быстрее
		l.rsvd += 2048 - h%2048
	}
	l.clusters = (l.total - l.rsvd - 2*l.size) / l.spc
	if l.clusters < 65525 {
		return l, errors.New("Флешка слишком маленькая для FAT32")
	}
	return l, nil
}

func fatFormat(f io.WriterAt, disk int64, id uint32, step func(pct int)) error {
	l, err := fatPlan(disk)
	if err != nil {
		return err
	}
	le := binary.LittleEndian
	at := func(sec uint32, b []byte) {
		if err == nil {
			_, err = f.WriteAt(b, int64(sec)*fatSec)
		}
	}
	// сначала стираем прежние таблицы (MBR, GPT и её копию в конце), новую пишем последней
	zero := make([]byte, 1<<20)
	at(0, zero)
	if err == nil {
		_, err = f.WriteAt(zero, disk/fatSec*fatSec-int64(len(zero)))
	}
	end := l.rsvd + 2*l.size + l.spc
	last := -1
	for s := uint32(0); s < end && err == nil; s += 2048 {
		at(fatStart+s, zero[:min(2048, end-s)*fatSec])
		if p := int(uint64(s) * 100 / uint64(end)); p != last {
			last = p
			step(p)
		}
	}
	b := make([]byte, fatSec)
	copy(b, "\xEB\x58\x90MSWIN4.1")
	le.PutUint16(b[11:], fatSec)
	b[13] = byte(l.spc)
	le.PutUint16(b[14:], uint16(l.rsvd))
	b[16] = 2 // копий FAT
	b[21] = 0xF8
	le.PutUint16(b[24:], 63)
	le.PutUint16(b[26:], 255)
	le.PutUint32(b[28:], fatStart)
	le.PutUint32(b[32:], l.total)
	le.PutUint32(b[36:], l.size)
	le.PutUint32(b[44:], 2) // корневая папка
	le.PutUint16(b[48:], 1) // FSInfo
	le.PutUint16(b[50:], 6) // копия загрузочного сектора
	b[64], b[66] = 0x80, 0x29
	le.PutUint32(b[67:], id)
	copy(b[71:], "B315       FAT32   ")
	b[510], b[511] = 0x55, 0xAA
	i := make([]byte, fatSec)
	copy(i, "RRaA")
	copy(i[484:], "rrAa")
	le.PutUint32(i[488:], l.clusters-1)
	le.PutUint32(i[492:], 3)
	i[510], i[511] = 0x55, 0xAA
	for _, s := range []uint32{0, 6} {
		at(fatStart+s, b)
		at(fatStart+s+1, i)
	}
	t := make([]byte, fatSec)
	le.PutUint32(t, 0x0FFFFFF8)
	le.PutUint32(t[4:], 0x0FFFFFFF)
	le.PutUint32(t[8:], 0x0FFFFFFF)
	at(fatStart+l.rsvd, t)
	at(fatStart+l.rsvd+l.size, t)
	r := make([]byte, fatSec)
	copy(r, "B315       \x08")
	at(fatStart+l.rsvd+2*l.size, r)
	m := make([]byte, fatSec)
	le.PutUint32(m[440:], id)
	copy(m[446:], []byte{0, 0xFE, 0xFF, 0xFF, 0x0C, 0xFE, 0xFF, 0xFF})
	le.PutUint32(m[454:], fatStart)
	le.PutUint32(m[458:], l.total)
	m[510], m[511] = 0x55, 0xAA
	at(0, m)
	return err
}

func fatMain(dev, pct string) {
	// O_EXCL: ядро откажет, если с диска что-то подключено, и не даст подключить, пока пишем
	f, err := os.OpenFile(dev, os.O_RDWR|os.O_EXCL, 0)
	if err != nil {
		if errors.Is(err, syscall.EBUSY) {
			fmt.Println("ERR Флешка занята. Выньте её, вставьте снова и повторите")
		} else {
			fmt.Println("ERR Флешка не открылась")
		}
		os.Exit(1)
	}
	n, err := f.Seek(0, io.SeekEnd)
	if err == nil {
		err = fatFormat(f, n, uint32(time.Now().UnixNano()), func(p int) { os.WriteFile(pct, []byte(strconv.Itoa(p)+"\n"), 0600) })
		var pe *os.PathError
		if errors.As(err, &pe) {
			fmt.Fprintln(os.Stderr, err)
			err = errors.New("Ошибка записи: флешка неисправна или защищена от записи")
		}
	}
	if e := f.Sync(); err == nil && e != nil {
		err = errors.New("Ошибка записи: флешка неисправна или защищена от записи")
	}
	if err != nil {
		fmt.Println("ERR", err)
		os.Exit(1)
	}
	if s, e := f.Stat(); e == nil && s.Mode()&os.ModeDevice != 0 {
		for i := 0; i < 5; i++ { // BLKRRPART: перечитать таблицу разделов
			if _, _, no := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), 0x125F, 0); no == 0 {
				break
			}
			time.Sleep(time.Second)
		}
	}
	f.Close()
	fmt.Println("OK")
}
