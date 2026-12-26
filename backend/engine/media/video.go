package media

import (
	"encoding/binary"
	"io"
)

// MP4 and MOV are the types of a Video.
const (
	MP4 = "video/mp4"
	MOV = "video/quicktime"
)

// Clip is what a video says of itself.
type Clip struct {
	Type          string
	Width, Height int
	Seconds       float64
}

// Reach is a video in the disk.
type Reach interface {
	io.ReaderAt
	io.WriterAt
}

// boxes that may say where and by whom a video was made: https://developer.apple.com/documentation/quicktime-file-format/user_data_atoms
var personal = map[string]bool{"udta": true, "meta": true, "uuid": true}

// seen are the tracks that somebody watches, hears or reads. Cameras and phones write others, with
// where they were at each second.
var seen = map[string]bool{"vide": true, "soun": true, "text": true, "sbtl": true, "subt": true, "clcp": true, "tmcd": true}

// box is one part of a video: where it starts, and where its content does and ends.
type box struct {
	kind            string
	start, from, to int64
}

// Video reads the head of an MP4 or of a MOV, and takes out of it where and by whom it was
// recorded. The pictures are not opened: the networks do that.
func Video(file Reach, size int64) (*Clip, error) {
	broken := refuse("broken", "The video cannot be read.")
	clip := &Clip{}
	hasMovie := false
	err := each(file, 0, size, func(b box) error {
		switch b.kind {
		case "ftyp":
			var brand [4]byte
			if _, err := file.ReadAt(brand[:], b.from); err != nil {
				return broken
			}
			if clip.Type = MP4; string(brand[:]) == "qt  " {
				clip.Type = MOV
			}
		case "moov":
			hasMovie = true

			return clip.movie(file, b)
		case "meta", "uuid":
			return hide(file, b)
		}

		return nil
	})
	if clip.Type == "" {
		return nil, refuse("type", "The file is not an MP4 or a MOV.")
	}
	if err != nil || !hasMovie || clip.Width == 0 || clip.Seconds <= 0 {
		return nil, broken
	}

	return clip, nil
}

func (c *Clip) movie(file Reach, movie box) error {
	return each(file, movie.from, movie.to, func(b box) error {
		switch {
		case personal[b.kind]:
			return hide(file, b)
		case b.kind == "mvhd":
			return c.length(file, b.from)
		case b.kind == "trak":
			return c.track(file, b)
		}

		return nil
	})
}

func (c *Clip) track(file Reach, track box) error {
	handler := ""
	err := each(file, track.from, track.to, func(b box) error {
		switch {
		case personal[b.kind]:
			return hide(file, b)
		case b.kind == "tkhd":
			return c.size(file, b.from)
		case b.kind == "mdia":
			return each(file, b.from, b.to, func(b box) error {
				if b.kind != "hdlr" {
					return nil
				}
				var name [4]byte
				_, err := file.ReadAt(name[:], b.from+8)
				handler = string(name[:])

				return err
			})
		}

		return nil
	})
	if err != nil || seen[handler] {
		return err
	}

	// Without its table, nobody knows which bytes were of this track.
	return hide(file, track)
}

func (c *Clip) length(file io.ReaderAt, at int64) error {
	var head [32]byte
	if _, err := file.ReadAt(head[:], at); err != nil {
		return err
	}
	scale, length := binary.BigEndian.Uint32(head[12:]), uint64(binary.BigEndian.Uint32(head[16:]))
	if head[0] == 1 {
		scale, length = binary.BigEndian.Uint32(head[20:]), binary.BigEndian.Uint64(head[24:])
	}
	if scale > 0 {
		c.Seconds = float64(length) / float64(scale)
	}

	return nil
}

// size is the one of the largest track, as people see it: a phone writes lying down what was
// recorded standing up, and says how to turn it.
func (c *Clip) size(file io.ReaderAt, at int64) error {
	var version [1]byte
	if _, err := file.ReadAt(version[:], at); err != nil {
		return err
	}
	matrix := at + 40
	if version[0] == 1 {
		matrix += 12
	}
	var head [44]byte
	if _, err := file.ReadAt(head[:], matrix); err != nil {
		return err
	}
	width, height := int(binary.BigEndian.Uint32(head[36:])>>16), int(binary.BigEndian.Uint32(head[40:])>>16)
	if binary.BigEndian.Uint32(head[0:]) == 0 && binary.BigEndian.Uint32(head[4:]) != 0 {
		width, height = height, width
	}
	if width*height > c.Width*c.Height {
		c.Width, c.Height = width, height
	}

	return nil
}

// hide turns a box into one that nobody reads, and cleans what it had.
func hide(file Reach, b box) error {
	if _, err := file.WriteAt([]byte("free"), b.start+4); err != nil {
		return err
	}
	nothing := make([]byte, min(b.to-b.from, 1<<20))
	for at := b.from; at < b.to; at += int64(len(nothing)) {
		if _, err := file.WriteAt(nothing[:min(b.to-at, int64(len(nothing)))], at); err != nil {
			return err
		}
	}

	return nil
}

// each gives the boxes in a part of the file.
func each(file io.ReaderAt, from, to int64, found func(box) error) error {
	for count := 0; from+8 <= to; count++ {
		var head [16]byte
		if _, err := file.ReadAt(head[:8], from); err != nil {
			return err
		}
		size, start := int64(binary.BigEndian.Uint32(head[:4])), from+8
		switch size {
		case 0: // up to the end
			size = to - from
		case 1:
			if _, err := file.ReadAt(head[8:], start); err != nil {
				return err
			}
			size, start = int64(binary.BigEndian.Uint64(head[8:])), start+8
		}
		if size < start-from || size > to-from || count > 10_000 {
			return io.ErrUnexpectedEOF
		}
		if err := found(box{string(head[4:8]), from, start, from + size}); err != nil {
			return err
		}
		from += size
	}

	return nil
}
