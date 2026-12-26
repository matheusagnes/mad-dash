package repository

import (
	"errors"
	"io"
	"os"

	"github.com/go-git/go-git/v5/plumbing/format/packfile"
	"github.com/go-git/go-git/v5/storage/filesystem"
)

// What a repository may open to. A few bytes of a pack can say "that one a thousand times", so
// it is measured by what it declares, before anything is opened in memory.
const (
	mostObjects   = 250_000
	largestObject = 32 << 20
	largestOpen   = 512 << 20
)

var errTooLarge = errors.New("repository: it opens to more than anybody reads here")

// store keeps the pack that arrives beside the others until it is measured.
type store struct {
	*filesystem.Storage
	folder string
	refuse bool // a pack was too large
}

func (s *store) PackfileWriter() (io.WriteCloser, error) {
	file, err := os.CreateTemp(s.folder, "arriving-*")
	if err != nil {
		return nil, err
	}

	return &arriving{File: file, to: s}, nil
}

type arriving struct {
	*os.File
	to *store
}

func (a *arriving) Close() error {
	err := a.keep()

	return errors.Join(err, a.File.Close(), os.Remove(a.Name()))
}

func (a *arriving) keep() error {
	if size, err := a.Seek(0, io.SeekEnd); err != nil || size == 0 {
		return err
	}
	if _, err := a.Seek(0, io.SeekStart); err != nil {
		return err
	}
	if err := measure(a.File); err != nil {
		a.to.refuse = errors.Is(err, errTooLarge)

		return err
	}
	if _, err := a.Seek(0, io.SeekStart); err != nil {
		return err
	}
	to, err := a.to.Storage.PackfileWriter()
	if err != nil {
		return err
	}
	_, err = io.Copy(to, a.File)

	return errors.Join(err, to.Close())
}

// measure adds what each object says that it has. The one of a delta is inside of it, and only
// its first bytes are kept.
func measure(pack io.ReadSeeker) error {
	scanner := packfile.NewScanner(pack)
	_, count, err := scanner.Header()
	if err != nil {
		return err
	}
	if count > mostObjects {
		return errTooLarge
	}
	total := int64(0)
	for range count {
		header, err := scanner.NextObjectHeader()
		if err != nil {
			return err
		}
		if header.Length > largestObject {
			return errTooLarge
		}
		total += header.Length
		var begin first
		if _, _, err := scanner.NextObject(&begin); err != nil {
			return err
		}
		if header.Type.IsDelta() {
			opened, ok := begin.target()
			if !ok {
				return packfile.ErrInvalidDelta
			}
			if opened > largestObject {
				return errTooLarge
			}
			total += opened
		}
		if total > largestOpen {
			return errTooLarge
		}
	}

	return nil
}

// first keeps the beginning of what is written to it: two sizes, of ten bytes each at most.
type first struct {
	kept [20]byte
	n    int
}

func (f *first) Write(p []byte) (int, error) {
	f.n += copy(f.kept[f.n:], p)

	return len(p), nil
}

// target is the size of what a delta makes, which comes after the size of what it begins with.
func (f *first) target() (size int64, ok bool) {
	at := 0
	for range 2 {
		size = 0
		for shift := 0; ; shift += 7 {
			if at == f.n || shift > 56 {
				return 0, false
			}
			b := f.kept[at]
			at++
			size |= int64(b&0x7f) << shift
			if b < 0x80 {
				break
			}
		}
	}

	return size, true
}
