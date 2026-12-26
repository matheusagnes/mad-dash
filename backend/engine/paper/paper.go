// Package paper makes PDF files with Typst, a program that is installed beside the
// application. What people wrote goes to it as data, in a directory of each document that
// has nothing else and is erased at the end.
package paper

import (
	"bytes"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/pdfcpu/pdfcpu/pkg/api"

	"app/engine/font"
)

var (
	// ErrMissing says that there is no Typst here.
	ErrMissing = errors.New("paper: Typst is not installed")
	// ErrTooLarge is for a document over the limits.
	ErrTooLarge = errors.New("paper: the document is too large")
	// ErrTooLong is for one that takes too long.
	ErrTooLong = errors.New("paper: the document takes too long")
)

// Limits keep one document from holding the server.
type Limits struct {
	Lines  int
	Pages  int
	Bytes  int64
	Time   time.Duration
	Memory uint64 // of the program, where the system can hold it
	AtOnce int    // documents that are made at the same time
}

// Press makes documents. It may be used by many at once: the ones over the limit wait.
type Press struct {
	program string
	limits  Limits
	places  chan struct{}
	// partLines is how many lines the program has in its memory at a time.
	partLines int
	// families are the names of the fonts, by what is in them.
	families sync.Map
}

//go:embed *.typ
var templates embed.FS

// Find looks for the program, by its name or by its path.
func Find(program string, limits Limits) (*Press, error) {
	api.DisableConfigDir() // it would write one in the home of who runs this
	path, err := exec.LookPath(program)
	if err != nil {
		return nil, ErrMissing
	}
	if path, err = filepath.Abs(path); err != nil {
		return nil, err
	}

	return &Press{program: path, limits: limits, places: make(chan struct{}, limits.AtOnce), partLines: 2000}, nil
}

// desk is the directory of one document.
type desk struct {
	press *Press
	path  string
}

// at gives a desk to work, until the time of the document ends.
func (p *Press) at(ctx context.Context, work func(context.Context, *desk) error) (err error) {
	select {
	case p.places <- struct{}{}:
		defer func() { <-p.places }()
	case <-ctx.Done():
		return ctx.Err()
	}
	path, err := os.MkdirTemp("", "mad-dash-paper-")
	if err != nil {
		return fmt.Errorf("paper: %w", err)
	}
	defer func() { err = errors.Join(err, os.RemoveAll(path)) }()
	for _, files := range []fs.FS{templates, font.Files} {
		if err := os.CopyFS(path, files); err != nil {
			return fmt.Errorf("paper: %w", err)
		}
	}
	limited, cancel := context.WithTimeoutCause(ctx, p.limits.Time, ErrTooLong)
	defer cancel()
	if err := work(limited, &desk{p, path}); err != nil {
		if limited.Err() != nil {
			return context.Cause(limited)
		}

		return err
	}

	return nil
}

// ErrFont is for a font that the program cannot read, or whose name cannot be written.
var ErrFont = errors.New("paper: the font cannot be used")

var plainName = regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{N} _.-]*$`)

// Font reads the file of an organization. The program takes "Bold" and the like from the names
// of the fonts, so it is asked how it knows this one.
func (p *Press) Font(ctx context.Context, content []byte) (*font.Font, error) {
	sum := sha256.Sum256(content)
	name, isKnown := p.families.Load(sum)
	if !isKnown {
		err := p.at(ctx, func(ctx context.Context, d *desk) error {
			if err := os.Mkdir(d.file("one"), 0o700); err != nil {
				return fmt.Errorf("paper: %w", err)
			}
			if err := d.keep("one/font"+fontEnding, content); err != nil {
				return err
			}
			said, err := d.call(ctx, "fonts", "--font-path", d.file("one"), "--ignore-system-fonts", "--ignore-embedded-fonts")
			name = strings.TrimSpace(string(said))

			return err
		})
		if err != nil {
			return nil, err
		}
		p.families.Store(sum, name)
	}
	if !plainName.MatchString(name.(string)) {
		return nil, ErrFont
	}
	read, err := font.Read(name.(string), content)
	if err != nil {
		return nil, errors.Join(ErrFont, err)
	}

	return read, nil
}

// fontEnding is what the program looks for: it reads what is in the file, of either kind.
const fontEnding = ".ttf"

// letters puts the font in the desk.
func (d *desk) letters(chosen *font.Font) error {
	if chosen == nil || chosen.Content == nil {
		return nil
	}

	return d.keep("font"+fontEnding, chosen.Content)
}

// names are the fonts to ask for: Inter has the letters that the other one does not.
func names(chosen *font.Font) []string {
	if chosen == nil || chosen.Content == nil {
		return []string{font.Family}
	}

	return []string{chosen.Family, font.Family}
}

func (d *desk) keep(name string, content []byte) error {
	if err := os.WriteFile(d.file(name), content, 0o600); err != nil {
		return fmt.Errorf("paper: %w", err)
	}

	return nil
}

func (d *desk) file(name string) string { return filepath.Join(d.path, name) }

func (d *desk) write(name string, value any) error {
	text, err := json.Marshal(value)
	if err == nil {
		err = os.WriteFile(d.file(name), text, 0o600)
	}
	if err != nil {
		return fmt.Errorf("paper: %w", err)
	}

	return nil
}

// run calls the program, which sees no variable of the application, no other font, and no
// directory but this one. The templates import no package, so it never needs the network.
func (d *desk) run(ctx context.Context, command string, arguments ...string) ([]byte, error) {
	return d.call(ctx, append([]string{
		command, "--root", d.path, "--font-path", d.path, "--ignore-system-fonts",
		"--package-path", d.file("none"), "--package-cache-path", d.file("none"), "--jobs", "2",
	}, arguments...)...)
}

func (d *desk) call(ctx context.Context, arguments ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, d.press.program, arguments...)
	cmd.Dir, cmd.Env, cmd.WaitDelay = d.path, []string{}, time.Second
	var said, failed bytes.Buffer
	cmd.Stdout, cmd.Stderr = &said, &failed
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("paper: %w", err)
	}
	if err := errors.Join(limitMemory(cmd.Process.Pid, d.press.limits.Memory), cmd.Wait()); err != nil {
		if strings.Contains(failed.String(), "memory allocation") {
			return nil, ErrTooLarge
		}

		return nil, fmt.Errorf("paper: %w: %.500s", err, failed.String())
	}

	return said.Bytes(), nil
}
