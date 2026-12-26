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

// Video reads the head of an MP4 or of a MOV, and takes out of it where it was recorded. The
// pictures are not opened: the networks do that.
func Video(file Reach, size int64) (*Clip, error) {
	broken := refuse("broken", "The video cannot be read.")
	clip := &Clip{}
	hasMovie := false
	err := each(file, 0, size, func(kind string, from, to int64) error {
		switch kind {
		case "ftyp":
			var brand [4]byte
			if _, err := file.ReadAt(brand[:], from); err != nil {
				return broken
			}
			if clip.Type = MP4; string(brand[:]) == "qt  " {
				clip.Type = MOV
			}
		case "moov":
			hasMovie = true

			return clip.movie(file, from, to)
		case "meta", "uuid":
			return hide(file, from)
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

func (c *Clip) movie(file Reach, from, to int64) error {
	return each(file, from, to, func(kind string, from, to int64) error {
		switch {
		case personal[kind]:
			return hide(file, from)
		case kind == "mvhd":
			return c.length(file, from)
		case kind == "trak":
			return each(file, from, to, func(kind string, from, _ int64) error {
				switch {
				case personal[kind]:
					return hide(file, from)
				case kind == "tkhd":
					return c.size(file, from)
				}

				return nil
			})
		}

		return nil
	})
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

// hide turns a box into one that nobody reads. Its content is cleaned too.
func hide(file Reach, content int64) error {
	var size [8]byte
	start := content - 8
	if _, err := file.ReadAt(size[:], start); err != nil {
		return err
	}
	length := int64(binary.BigEndian.Uint32(size[:4])) - 8
	if length < 0 || length > 64<<20 { // one with a long size is left with its name only
		length = 0
	}
	if _, err := file.WriteAt([]byte("free"), start+4); err != nil {
		return err
	}
	_, err := file.WriteAt(make([]byte, length), content)

	return err
}

// each gives the content of the boxes in a part of the file.
func each(file io.ReaderAt, from, to int64, box func(kind string, from, to int64) error) error {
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
		if err := box(string(head[4:8]), start, from+size); err != nil {
			return err
		}
		from += size
	}

	return nil
}
