package media

import (
	"bytes"
	"encoding/binary"
	"io"
	"strings"
	"testing"
)

type disk []byte

func (d disk) ReadAt(p []byte, at int64) (int, error) { return bytes.NewReader(d).ReadAt(p, at) }
func (d disk) WriteAt(p []byte, at int64) (int, error) {
	if int(at)+len(p) > len(d) {
		return 0, io.ErrShortWrite
	}

	return copy(d[at:], p), nil
}

func atom(kind string, content ...[]byte) []byte {
	all := bytes.Join(content, nil)

	return append(append(binary.BigEndian.AppendUint32(nil, uint32(len(all)+8)), kind...), all...)
}

// long writes its size in the eight bytes after its name.
func long(kind string, content ...[]byte) []byte {
	all := bytes.Join(content, nil)

	return append(binary.BigEndian.AppendUint64(append([]byte{0, 0, 0, 1}, kind...), uint64(len(all)+16)), all...)
}

func numbers(values ...uint32) []byte {
	var all []byte
	for _, value := range values {
		all = binary.BigEndian.AppendUint32(all, value)
	}

	return all
}

func track(handler string, width, height uint32, more ...[]byte) []byte {
	// Turned by a quarter, as a phone that was standing up writes it.
	head := numbers(0, 0, 0, 1, 0, 5000, 0, 0, 0, 0, 0, 1<<16, 0, ^uint32(1<<16)+1, 0, 0, 0, 0, 1<<30, width<<16, height<<16)

	return atom("trak", append([][]byte{atom("tkhd", head), atom("mdia", atom("hdlr", numbers(0, 0), []byte(handler), make([]byte, 12)))}, more...)...)
}

func TestAVideoSaysNothingOfWhereItWasRecorded(t *testing.T) {
	const place = "-22.9068-043.1729/"
	frames := atom("mdat", []byte("the pictures and the sound"))
	written := append(append([]byte{}, 0, 18), "\x15\xc7"+place...)
	apple := atom("meta", atom("keys", []byte("mdtacom.apple.quicktime.location.ISO6709")), atom("ilst", atom("data", []byte(place))))
	made := func(boxes ...[]byte) disk {
		movie := append([][]byte{atom("mvhd", numbers(0, 0, 0, 1000, 5000, 0, 0, 0))}, boxes...)

		return bytes.Join([][]byte{atom("ftyp", []byte("qt  "), numbers(0)), atom("moov", movie...), frames}, nil)
	}
	picture := track("vide", 1920, 1080)
	for name, file := range map[string]disk{
		"in the movie":            made(atom("udta", atom("\xa9xyz", written)), picture),
		"with a long size":        made(long("udta", atom("\xa9xyz", written)), picture),
		"in the keys of a phone":  made(picture, apple),
		"in the track":            made(track("vide", 1920, 1080, atom("udta", atom("\xa9xyz", written)), apple)),
		"at each second":          made(picture, track("meta", 0, 0, atom("free", []byte(place)))),
		"in a box up to the end":  append(made(picture), append([]byte{0, 0, 0, 0}, "uuid"+place...)...),
		"beside the whole movie":  append(made(picture), apple...),
		"in the box of a program": append(made(picture), atom("uuid", []byte(place))...),
	} {
		t.Run(name, func(t *testing.T) {
			if !strings.Contains(string(file), place) {
				t.Fatal("the test proves nothing")
			}
			size := len(file)
			clip, err := Video(file, int64(size))
			if err != nil {
				t.Fatal(err)
			}
			if *clip != (Clip{MOV, 1080, 1920, 5}) {
				t.Errorf("%+v", *clip)
			}
			for _, said := range []string{place, "\xa9xyz", "com.apple.quicktime.location"} {
				if strings.Contains(string(file), said) {
					t.Errorf("%q is still there", said)
				}
			}
			if len(file) != size || !bytes.Contains(file, frames) || !bytes.Contains(file, picture[8:100]) {
				t.Error("what people watch changed")
			}
			if again, err := Video(file, int64(size)); err != nil || *again != *clip {
				t.Errorf("it cannot be read any more: %+v %v", again, err)
			}
		})
	}
}

func TestWhatIsNotAVideoStaysOut(t *testing.T) {
	head, movie := atom("ftyp", []byte("isom"), numbers(0)), atom("mvhd", numbers(0, 0, 0, 1000, 5000, 0, 0, 0))
	for name, file := range map[string]disk{
		"words":            disk("only some words"),
		"no movie":         disk(head),
		"no pictures":      append(append(disk{}, head...), atom("moov", movie, track("soun", 0, 0))...),
		"no length":        append(append(disk{}, head...), atom("moov", track("vide", 10, 10))...),
		"cut in the movie": append(append(disk{}, head...), atom("moov", movie, track("vide", 10, 10))[:90]...),
	} {
		if clip, err := Video(file, int64(len(file))); err == nil {
			t.Errorf("%s: %+v", name, clip)
		}
	}
}
