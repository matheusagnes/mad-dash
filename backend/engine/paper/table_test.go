package paper

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"html"
	"iter"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/pdfcpu/pdfcpu/pkg/api"
)

var usual = Limits{Lines: 200_000, Pages: 5000, Bytes: 100 << 20, Time: 5 * time.Minute, Memory: 4 << 30, AtOnce: 1}

func press(t testing.TB, limits Limits) *Press {
	t.Helper()
	p, err := Find(cmp.Or(os.Getenv("MD_TEST_TYPST"), "typst"), limits)
	if errors.Is(err, ErrMissing) {
		if os.Getenv("MD_TEST_TYPST") != "" {
			t.Fatal(err)
		}
		t.Skip("Typst is not installed: tell where it is in MD_TEST_TYPST")
	}
	if err != nil {
		t.Fatal(err)
	}

	return p
}

func each(lines []Line) iter.Seq2[Line, error] {
	return func(yield func(Line, error) bool) {
		for _, line := range lines {
			if !yield(line, nil) {
				return
			}
		}
	}
}

var sales = Table{
	Title: "Vendas por região", Note: "26/12/2026", Lang: "pt", Page: "Página {page} de {pages}",
	Columns: []Column{{"Cliente", false}, {"Cidade", false}, {"Valor", true}},
}

// grouped has groups of two levels, of the sizes asked, with the total of each one.
func grouped(sizes ...int) []Line {
	var lines []Line
	n := 0
	for region, size := range sizes {
		name := fmt.Sprintf("Região %d", region+1)
		lines = append(lines, Line{Group, 0, []string{name}, false})
		for city := range 2 {
			inner := fmt.Sprintf("%s, cidade %d", name, city+1)
			lines = append(lines, Line{Group, 1, []string{inner}, false})
			for range size / 2 {
				n++
				lines = append(lines, Line{Row, 0, []string{fmt.Sprintf("Cliente %d", n), "São Paulo", fmt.Sprint(n) + ",00"}, false})
			}
			lines = append(lines, Line{Total, 1, []string{"Total de " + inner, "", "1,00"}, false})
		}
		lines = append(lines, Line{Total, 0, []string{"Total de " + name, "", "2,00"}, false})
	}

	return lines
}

// layout is what the reader sees: for each page, the first line on it and its number, and
// where each group begins.
func layout(t *testing.T, p *Press, lines []Line) (starts []string, marks []mark, pages, parts int) {
	t.Helper()
	err := p.at(t.Context(), func(ctx context.Context, d *desk) error {
		var err error
		parts, marks, pages, err = d.measure(ctx, sales, each(lines))
		if err != nil {
			return err
		}
		for i := range parts {
			starts = append(starts, d.starts(t, ctx, i)...)
		}

		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	return starts, marks, pages, parts
}

// starts are the first lines of the pages of a part.
func (d *desk) starts(t *testing.T, ctx context.Context, i int) []string {
	t.Helper()
	text, err := os.ReadFile(d.file(partName(i)))
	if err != nil {
		t.Fatal(err)
	}
	var one part
	if err := json.Unmarshal(text, &one); err != nil {
		t.Fatal(err)
	}
	one.Measuring = true
	if err := d.write("part.json", one); err != nil {
		t.Fatal(err)
	}
	answer, err := d.run(ctx, "query", "table.typ", "<starts>", "--field", "value", "--one")
	if err != nil {
		t.Fatal(err)
	}
	var rows []int
	if err := json.Unmarshal(answer, &rows); err != nil {
		t.Fatal(err)
	}
	var said []string
	for _, row := range rows {
		said = append(said, one.Rows[row].Cells[0])
	}

	return said
}

// words is the text of the document. In a PDF it is only the shapes of the letters, so the
// same template is drawn as HTML.
func words(t *testing.T, p *Press, table Table, lines []Line) string {
	t.Helper()
	var text []byte
	err := p.at(t.Context(), func(ctx context.Context, d *desk) error {
		if _, _, _, err := d.measure(ctx, table, each(lines)); err != nil {
			return err
		}
		if err := os.Rename(d.file(partName(0)), d.file("part.json")); err != nil {
			return err
		}
		if _, err := d.run(ctx, "compile", "--features", "html", "table.typ", d.file("table.html")); err != nil {
			return err
		}
		var err error
		text, err = os.ReadFile(d.file("table.html"))

		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	return html.UnescapeString(string(text))
}

// The document in parts has to be the one that is made at once: the same lines on the same
// pages, under the same groups.
func TestNoPageShowsWhereAPartEnds(t *testing.T) {
	for name, sizes := range map[string][]int{
		"many groups":                  {30, 40, 50, 60, 70, 80, 90, 20, 10, 30},
		"a group in two parts":         {100, 200, 20},
		"a group in more than three":   {20, 900, 20},
		"a part that ends in a total":  {190, 190, 190},
		"groups of one line, in a row": {2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2},
	} {
		t.Run(name, func(t *testing.T) {
			lines := grouped(sizes...)
			p := press(t, usual)
			p.partLines = len(lines) + 1
			wantStarts, wantMarks, wantPages, one := layout(t, p, lines)
			if one != 1 {
				t.Fatalf("it was made in %d parts", one)
			}
			for _, size := range []int{150, 201} {
				p.partLines = size
				starts, marks, pages, parts := layout(t, p, lines)
				if parts < 2 || strings.Contains(name, "three") && parts < 4 {
					t.Errorf("only %d parts", parts)
				}
				if pages != wantPages || fmt.Sprint(starts) != fmt.Sprint(wantStarts) {
					t.Errorf("parts of %d: %d pages, and %d at once\n%v\n%v", size, pages, wantPages, starts, wantStarts)
				}
				if fmt.Sprint(marks) != fmt.Sprint(wantMarks) {
					t.Errorf("parts of %d: the groups are in %v, and at once in %v", size, marks, wantMarks)
				}
			}
		})
	}
}

func TestTheJoinedFile(t *testing.T) {
	lines := grouped(100, 300, 200)
	make := func(size int) ([]byte, int) {
		p := press(t, usual)
		p.partLines = size
		var file bytes.Buffer
		pages, err := p.Table(t.Context(), sales, each(lines), &file)
		if err != nil {
			t.Fatal(err)
		}

		return file.Bytes(), pages
	}
	once, _ := make(10_000)
	joined, pages := make(300)

	if found, err := api.PageCount(t.Context(), bytes.NewReader(joined), nil); err != nil || found != pages {
		t.Errorf("%d pages, and it says %d: %v", found, pages, err)
	}
	if err := api.Validate(t.Context(), bytes.NewReader(joined), nil, nil); err != nil {
		t.Error(err)
	}
	// Each part brings the letters that it uses again. That is little beside its 2,000 lines.
	if more := len(joined) - len(once); more > 2*25<<10 {
		t.Errorf("two more parts take %d bytes more", more)
	}
	info, err := api.PDFInfo(t.Context(), bytes.NewReader(joined), "", nil, false, nil)
	if err != nil || info.Title != sales.Title {
		t.Errorf("the title is %q: %v", info.Title, err)
	}
	marks, err := api.Bookmarks(t.Context(), bytes.NewReader(joined), nil)
	if err != nil || len(marks) != 3 {
		t.Fatalf("bookmarks: %v %v", marks, err)
	}
	pageBefore := 0
	for i, mark := range marks {
		if mark.Title != fmt.Sprintf("Região %d", i+1) || mark.PageFrom <= pageBefore {
			t.Errorf("bookmark %d is %q at page %d", i, mark.Title, mark.PageFrom)
		}
		pageBefore = mark.PageFrom
	}
}

func TestWhatPeopleWroteIsOnlyText(t *testing.T) {
	p := press(t, usual)
	outside := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(outside, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	hostile := []string{
		`#import "@preview/x:1.0.0"`, `#eval("1+1")`, `$x^2$`, `*a* _b_`, `@ref <line>`, `\ \u{41}`, `#read("` + outside + `")`,
		`"]) #panic()`, "= Title\n- item", `<img src=x onerror=alert(1)>`, "\x00\x07", "\xff\xfe", "", strings.Repeat("x", 100_000), strings.Repeat("a ", 50_000), "שלום 世界 🎉",
	}
	var lines []Line
	for i, text := range hostile {
		lines = append(lines, Line{Group, 0, []string{text}, false}, Line{Row, 0, []string{text, text, text}, false}, Line{Total, 0, []string{text, fmt.Sprint(i)}, false})
	}
	table := sales
	table.Title, table.Note, table.Columns = hostile[0]+hostile[4], hostile[1], []Column{{hostile[2], false}, {hostile[7], false}, {hostile[9], true}}
	var file bytes.Buffer
	if _, err := p.Table(t.Context(), table, each(lines), &file); err != nil {
		t.Fatal(err)
	}
	written := words(t, p, table, lines)
	for _, text := range []string{"#import", `#eval("1+1")`, "$x^2$", "*a* _b_", "@ref <line>", "<img src=x"} {
		if !strings.Contains(written, text) {
			t.Errorf("%q was not written as it is", text)
		}
	}
}

func TestLimits(t *testing.T) {
	lines := grouped(400)
	for name, c := range map[string]struct {
		change func(*Limits)
		want   error
	}{
		"lines": {func(l *Limits) { l.Lines = 100 }, ErrTooLarge},
		"pages": {func(l *Limits) { l.Pages = 2 }, ErrTooLarge},
		"bytes": {func(l *Limits) { l.Bytes = 100 }, ErrTooLarge},
		"time":  {func(l *Limits) { l.Time = 20 * time.Millisecond }, ErrTooLong},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("TMPDIR", t.TempDir())
			limits := usual
			c.change(&limits)
			var file bytes.Buffer
			if _, err := press(t, limits).Table(t.Context(), sales, each(lines), &file); !errors.Is(err, c.want) {
				t.Errorf("got %v", err)
			}
			if left, _ := os.ReadDir(os.TempDir()); len(left) > 0 || file.Len() > 0 {
				t.Errorf("it left %v and %d bytes", left, file.Len())
			}
		})
	}
	failed := errors.New("the database went away")
	broken := func(yield func(Line, error) bool) { yield(Line{}, failed) }
	if _, err := press(t, usual).Table(t.Context(), sales, broken, new(bytes.Buffer)); !errors.Is(err, failed) {
		t.Errorf("got %v", err)
	}
	if _, err := Find("no-such-program", usual); !errors.Is(err, ErrMissing) {
		t.Errorf("got %v", err)
	}
	if pages, err := press(t, usual).Table(t.Context(), sales, each(nil), new(bytes.Buffer)); err != nil || pages != 1 {
		t.Errorf("a table without lines: %d %v", pages, err)
	}
}

// memory is the most that the program used in any run.
func memory() float64 {
	var used syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_CHILDREN, &used); err != nil {
		return 0
	}
	if runtime.GOOS == "darwin" {
		return float64(used.Maxrss >> 20) // in bytes there
	}

	return float64(used.Maxrss >> 10)
}

// BenchmarkTable is what docs/self-hosting.md tells of.
func BenchmarkTable(b *testing.B) {
	p := press(b, usual)
	for _, rows := range []int{1000, 10_000, 50_000} {
		lines := grouped(rows/4, rows/4, rows/4, rows/4)
		b.Run(fmt.Sprint(rows), func(b *testing.B) {
			for b.Loop() {
				var file bytes.Buffer
				pages, err := p.Table(b.Context(), sales, each(lines), &file)
				if err != nil {
					b.Fatal(err)
				}
				b.ReportMetric(float64(pages), "pages")
				b.ReportMetric(float64(file.Len()>>10), "KB")
				b.ReportMetric(memory(), "MB-program")
			}
		})
	}
}
