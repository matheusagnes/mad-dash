package repository

import (
	"bytes"
	"compress/zlib"
	"context"
	"crypto/sha1"
	"encoding/binary"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/go-git/go-billy/v5/osfs"
	"github.com/go-git/go-git/v5/plumbing/cache"
	"github.com/go-git/go-git/v5/plumbing/format/packfile"
	"github.com/go-git/go-git/v5/storage/filesystem"
)

// written is a pack made by hand, as a server that means harm would make it.
type written struct {
	bytes.Buffer
	count int
	last  int // where the last object begins
}

func number(size int) (encoded []byte) {
	for ; size >= 0x80; size >>= 7 {
		encoded = append(encoded, byte(size)|0x80)
	}

	return append(encoded, byte(size))
}

func (w *written) object(kind byte, size int, before, content []byte) {
	w.last = w.Len()
	w.count++
	begin := kind<<4 | byte(size&15)
	if size >>= 4; size > 0 {
		w.WriteByte(begin | 0x80)
		w.Write(number(size))
	} else {
		w.WriteByte(begin)
	}
	w.Write(before)
	to := zlib.NewWriter(w)
	to.Write(content)
	to.Close()
}

// repeats adds a delta that is what the last object has, many times.
func (w *written) repeats(size, times int) (opened int) {
	delta := append(number(size), number(size*times)...)
	for range times {
		delta = append(delta, 0x80|0x40, byte(size>>16)) // copy size bytes from the beginning
	}
	back := w.Len() - w.last
	offset := []byte{byte(back & 0x7f)}
	for back >>= 7; back > 0; back >>= 7 {
		back--
		offset = append([]byte{byte(back&0x7f) | 0x80}, offset...)
	}
	w.object(6, len(delta), offset, delta)

	return size * times
}

func (w *written) pack() []byte {
	whole := binary.BigEndian.AppendUint32([]byte("PACK\x00\x00\x00\x02"), uint32(w.count))
	whole = append(whole, w.Bytes()...)
	sum := sha1.Sum(whole)

	return append(whole, sum[:]...)
}

func arrives(t *testing.T, pack []byte) (*store, error) {
	t.Helper()
	folder := t.TempDir()
	to := &store{Storage: filesystem.NewStorage(osfs.New(folder), cache.NewObjectLRU(cache.MiByte)), folder: folder}
	err := packfile.UpdateObjectStorage(to, bytes.NewReader(pack))
	if left, _ := os.ReadDir(folder); len(left) > 1 {
		t.Errorf("%d things are left in the folder", len(left))
	}

	return to, err
}

func TestASmallPackThatOpensToALotIsRefused(t *testing.T) {
	const size = 1 << 16

	good := &written{}
	good.object(3, size, nil, make([]byte, size))
	good.repeats(size, 3)
	if to, err := arrives(t, good.pack()); err != nil || to.refuse {
		t.Fatalf("a good one is refused: %v", err)
	}

	large := &written{}
	large.object(3, size, nil, make([]byte, size))
	large.repeats(size, 32*16) // 32 MiB, which is allowed, and then all of it again and again
	opened := 0
	for opened < 1<<30 {
		large.object(3, size, nil, make([]byte, size))
		opened += large.repeats(size, 32*16)
	}
	pack := large.pack()
	if len(pack) > 1<<20 {
		t.Fatalf("it is not small: %d bytes", len(pack))
	}
	if to, err := arrives(t, pack); !errors.Is(err, errTooLarge) || !to.refuse {
		t.Errorf("a pack of %d bytes that opens to %d gives %v", len(pack), opened, err)
	}

	one := &written{}
	one.object(3, size, nil, make([]byte, size))
	one.repeats(size, 32*16+1)
	if _, err := arrives(t, one.pack()); !errors.Is(err, errTooLarge) {
		t.Errorf("one object that is too large gives %v", err)
	}

	many := binary.BigEndian.AppendUint32([]byte("PACK\x00\x00\x00\x02"), mostObjects+1)
	if _, err := arrives(t, many); !errors.Is(err, errTooLarge) {
		t.Errorf("too many objects give %v", err)
	}
}

func TestOneOrganizationKeepsNobodyWaiting(t *testing.T) {
	places := &turns{all: make(chan struct{}, 2), of: map[int64]chan struct{}{}}
	end, err := places.take(t.Context(), 1)
	if err != nil {
		t.Fatal(err)
	}
	soon, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if _, err := places.take(soon, 1); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("the same organization has two places (%v)", err)
	}
	other, err := places.take(t.Context(), 2)
	if err != nil {
		t.Fatal(err)
	}
	end()
	again, err := places.take(t.Context(), 1)
	if err != nil {
		t.Fatal(err)
	}
	again()
	other()
	if len(places.all) != 0 {
		t.Errorf("%d places are still taken", len(places.all))
	}
}
