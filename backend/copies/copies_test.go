package copies_test

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"iter"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"app/copies"
	"app/engine/dbtest"
	"app/engine/failure"
	"app/engine/model"
	"app/engine/ordered"
	"app/engine/pivot"
	"app/engine/rollup"
	"app/engine/sqlgen"
	"app/engine/transport"
)

func decode(t testing.TB, text string) any {
	t.Helper()
	value, err := ordered.Decode([]byte(text))
	if err != nil {
		t.Fatal(err)
	}

	return value
}

func parse(t testing.TB, definition string) rollup.Definition {
	t.Helper()
	d, err := rollup.Parse(decode(t, definition))
	if err != nil {
		t.Fatal(err)
	}

	return d
}

var two = []rollup.Column{{Name: "d0", Type: model.String}, {Name: "m0", Type: model.Number}}

// same gives rows that all have one number, to see whether two tables were mixed.
func same(rows, number int) iter.Seq2[[]any, error] {
	return func(yield func([]any, error) bool) {
		for i := range rows {
			if !yield([]any{"row " + strconv.Itoa(i), int64(number)}, nil) {
				return
			}
		}
	}
}

func broken(rows iter.Seq2[[]any, error], err error) iter.Seq2[[]any, error] {
	return func(yield func([]any, error) bool) {
		for row := range rows {
			if !yield(row, nil) {
				return
			}
		}
		yield(nil, err)
	}
}

func newFile(t testing.TB) copies.File {
	t.Helper()

	return copies.File{Path: filepath.Join(t.TempDir(), "with ? and % in it", "org.sqlite")}
}

func reader(t testing.TB) *transport.Pools {
	t.Helper()
	pools := transport.NewPools(transport.Settings{Connect: time.Second, Statement: 20 * time.Second, Open: 4, Idle: time.Minute})
	t.Cleanup(pools.Close)

	return pools
}

// content is how many rows a table has, and the smallest and largest number in it.
func content(ctx context.Context, pools *transport.Pools, file copies.File, name string) (string, error) {
	source := transport.Source{Engine: transport.SQLite, Database: file.Path, ReadOnly: true}
	result, err := pools.Run(ctx, source, "select count(*), min(m0), max(m0) from "+name)
	if err != nil {
		return "", err
	}

	return fmt.Sprint(result.Rows[0]), nil
}

func expect(t *testing.T, file copies.File, name, want string) {
	t.Helper()
	got, err := content(t.Context(), reader(t), file, name)
	if err != nil {
		got = "error"
		if want != got {
			t.Error(err)
		}
	}
	if got != want {
		t.Errorf("%s has %s, want %s", name, got, want)
	}
}

func write(t *testing.T, file copies.File, name string, rows iter.Seq2[[]any, error]) error {
	t.Helper()

	return file.Write(t.Context(), name, two, rows, plenty, anything)
}

func anything(context.Context, copies.Size) error { return nil }

func TestATableIsReplacedAsAWhole(t *testing.T) {
	file := newFile(t)
	var size copies.Size
	err := file.Write(t.Context(), "mat_a", two, same(1001, 1), plenty, func(_ context.Context, written copies.Size) error {
		size = written

		return nil
	})
	if want := (copies.Size{Rows: 1001, Bytes: 1001*8 + 10*5 + 90*6 + 900*7 + 1*8}); size != want || err != nil {
		t.Errorf("got %+v, %v, want %+v", size, err, want)
	}
	expect(t, file, "mat_a", "[1001 1 1]")

	stopped := errors.New("the source went away")
	if err := write(t, file, "mat_a", broken(same(500, 2), stopped)); !errors.Is(err, stopped) {
		t.Errorf("got %v", err)
	}
	expect(t, file, "mat_a", "[1001 1 1]")

	if err := write(t, file, "mat_a", same(3, 3)); err != nil {
		t.Error(err)
	}
	expect(t, file, "mat_a", "[3 3 3]")
	if err := write(t, file, "mat_a", same(0, 0)); err != nil {
		t.Error(err)
	}
	expect(t, file, "mat_a", "[0 <nil> <nil>]")
}

func TestATableTooLargeLeavesTheOneBefore(t *testing.T) {
	file := newFile(t)
	if err := write(t, file, "mat_a", same(5, 1)); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		limits  copies.Limits
		details string // empty when it fits
	}{
		{copies.Limits{Rows: 9, Bytes: 1 << 20}, `{"rows":10,"limit":9,"axis":"rows"}`},
		{copies.Limits{Rows: 100, Bytes: 40}, `{"bytes":52,"limit":40,"axis":"bytes"}`},
		{copies.Limits{Rows: 10, Bytes: 140}, ""},
	} {
		read := 0
		counted := func(yield func([]any, error) bool) {
			for row, err := range same(10, 2) {
				read++
				if !yield(row, err) {
					return
				}
			}
		}
		err := file.Write(t.Context(), "mat_a", two, counted, test.limits, anything)
		if test.details == "" {
			if err != nil {
				t.Error(err)
			}

			continue
		}
		var refused *failure.Error
		if !errors.As(err, &refused) || refused.Code != failure.CopyTooLarge {
			t.Errorf("got %v", err)

			continue
		}
		if got, _ := json.Marshal(refused.Details); string(got) != test.details {
			t.Errorf("got %s, want %s", got, test.details)
		}
		if strings.Contains(test.details, "bytes") && read > 4 {
			t.Errorf("read %d rows after the limit", read-4)
		}
		expect(t, file, "mat_a", "[5 1 1]")
	}
	expect(t, file, "mat_a", "[10 2 2]")
}

func TestWhoReadsSeesOneTableOrTheOther(t *testing.T) {
	file := newFile(t)
	if err := write(t, file, "mat_a", same(3000, 0)); err != nil {
		t.Fatal(err)
	}
	pools := reader(t)
	done := make(chan struct{})
	var readers sync.WaitGroup
	reads := make([]int, 4)
	for i := range reads {
		readers.Go(func() {
			for {
				select {
				case <-done:
					return
				default:
				}
				got, err := content(t.Context(), pools, file, "mat_a")
				var rows, lowest, highest int
				if err == nil {
					_, err = fmt.Sscanf(got, "[%d %d %d]", &rows, &lowest, &highest)
				}
				if err != nil || rows != 3000 || lowest != highest {
					t.Errorf("got %s, %v", got, err)

					return
				}
				reads[i]++
			}
		})
	}
	for number := range 20 {
		if err := write(t, file, "mat_a", same(3000, number+1)); err != nil {
			t.Error(err)
		}
	}
	close(done)
	readers.Wait()
	if slices.Min(reads) == 0 {
		t.Errorf("nobody read while it was written: %v", reads)
	}
}

// The other process is this same test, which does what the variable says.
func TestMain(m *testing.M) {
	file := copies.File{Path: os.Getenv("MD_TEST_COPIES_FILE")}
	switch os.Getenv("MD_TEST_COPIES_DOES") {
	case "":
		os.Exit(m.Run())
	case "write":
		for number := range 15 {
			if err := file.Write(context.Background(), "mat_b", two, same(2000, number), plenty, anything); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
		}
	case "die":
		rows := func(yield func([]any, error) bool) {
			for row, err := range same(5000, 2) {
				if !yield(row, err) {
					return
				}
			}
			process, _ := os.FindProcess(os.Getpid())
			_ = process.Kill()
			select {}
		}
		_ = file.Write(context.Background(), "mat_a", two, rows, plenty, anything)
	}
}

func another(t *testing.T, file copies.File, does string) *exec.Cmd {
	t.Helper()
	command := exec.CommandContext(t.Context(), os.Args[0])
	command.Env = append(os.Environ(), "MD_TEST_COPIES_FILE="+file.Path, "MD_TEST_COPIES_DOES="+does)
	command.Stderr = os.Stderr

	return command
}

func TestTwoProcessesWrite(t *testing.T) {
	file := newFile(t)
	other := another(t, file, "write")
	if err := other.Start(); err != nil {
		t.Fatal(err)
	}
	for number := range 15 {
		if err := write(t, file, "mat_a", same(2000, number)); err != nil {
			t.Error(err)
		}
	}
	if err := other.Wait(); err != nil {
		t.Error(err)
	}
	expect(t, file, "mat_a", "[2000 14 14]")
	expect(t, file, "mat_b", "[2000 14 14]")
}

func TestAProcessDiesWhileItWrites(t *testing.T) {
	file := newFile(t)
	if err := write(t, file, "mat_a", same(10, 1)); err != nil {
		t.Fatal(err)
	}
	if err := another(t, file, "die").Run(); err == nil {
		t.Fatal("the process should have been killed")
	}
	expect(t, file, "mat_a", "[10 1 1]")
	if names, err := file.Names(t.Context()); len(names) != 1 || err != nil {
		t.Errorf("it left %v, %v", names, err)
	}
	if err := write(t, file, "mat_a", same(10, 3)); err != nil {
		t.Error(err)
	}
	expect(t, file, "mat_a", "[10 3 3]")
}

// A slow source does not keep the other models from writing.
func TestTheFileIsFreeWhileTheSourceAnswers(t *testing.T) {
	file := newFile(t)
	slow := func(yield func([]any, error) bool) {
		if err := write(t, file, "mat_b", same(5, 5)); err != nil {
			t.Error(err)
		}
		yield([]any{"slow", int64(1)}, nil)
	}
	if err := write(t, file, "mat_a", slow); err != nil {
		t.Fatal(err)
	}
	expect(t, file, "mat_a", "[1 1 1]")
	expect(t, file, "mat_b", "[5 5 5]")
}

func TestAWriteThatIsCancelled(t *testing.T) {
	file := newFile(t)
	if err := write(t, file, "mat_a", same(5, 1)); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	rows := func(yield func([]any, error) bool) {
		for row, err := range same(5000, 2) {
			if !yield(row, err) {
				return
			}
			cancel()
		}
	}
	if err := file.Write(ctx, "mat_a", two, rows, plenty, anything); !errors.Is(err, context.Canceled) {
		t.Errorf("got %v", err)
	}
	expect(t, file, "mat_a", "[5 1 1]")
}

// only wants these tables.
func only(names ...string) func(context.Context) ([]string, error) {
	return func(context.Context) ([]string, error) { return names, nil }
}

func TestKeepingTheTablesInUse(t *testing.T) {
	file := newFile(t)
	if dropped, err := file.Keep(t.Context(), only()); dropped != nil || err != nil {
		t.Errorf("without a file: %v, %v", dropped, err)
	}
	if _, err := os.Stat(file.Path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("asking made the file: %v", err)
	}

	for _, name := range []string{"mat_a", "mat_b", "rollup_a", "rollup_b"} {
		if err := write(t, file, name, same(2000, 1)); err != nil {
			t.Fatal(err)
		}
	}
	failed := errors.New("nobody knows")
	if _, err := file.Keep(t.Context(), func(context.Context) ([]string, error) { return nil, failed }); !errors.Is(err, failed) {
		t.Errorf("got %v", err)
	}
	if names, err := file.Names(t.Context()); len(names) != 4 || err != nil {
		t.Errorf("without a list it left %v, %v", names, err)
	}
	if dropped, err := file.Keep(t.Context(), only("rollup_b", "rollup_c")); !slices.Equal(dropped, []string{"mat_a", "mat_b", "rollup_a"}) || err != nil {
		t.Errorf("got %v, %v", dropped, err)
	}
	expect(t, file, "rollup_b", "[2000 1 1]")

	if _, err := file.Keep(t.Context(), only()); err != nil {
		t.Error(err)
	}
	for _, part := range []string{"", "-wal"} {
		content, err := os.ReadFile(file.Path + part)
		if err != nil && !errors.Is(err, os.ErrNotExist) || strings.Contains(string(content), "row 1999") {
			t.Errorf("the rows are still in the file%s, %v", part, err)
		}
	}
}

// Until a table is recorded, nothing that cleans the file can see it.
func TestATableIsRecordedBeforeItCanBeDeleted(t *testing.T) {
	file := newFile(t)
	if err := write(t, file, "mat_a", same(5, 1)); err != nil {
		t.Fatal(err)
	}
	var recorded atomic.Pointer[string]
	recorded.Store(new("mat_a"))
	var dropped []string
	var cleaning sync.WaitGroup
	err := file.Write(t.Context(), "mat_b", two, same(5, 2), plenty, func(context.Context, copies.Size) error {
		cleaning.Go(func() {
			var err error
			dropped, err = file.Keep(t.Context(), func(context.Context) ([]string, error) { return []string{*recorded.Load()}, nil })
			if err != nil {
				t.Error(err)
			}
		})
		time.Sleep(100 * time.Millisecond)
		recorded.Store(new("mat_b"))

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	cleaning.Wait()
	if !slices.Equal(dropped, []string{"mat_a"}) {
		t.Errorf("it dropped %v", dropped)
	}

	replaced := errors.New("the model changed")
	err = file.Write(t.Context(), "mat_c", two, same(5, 3), plenty, func(context.Context, copies.Size) error { return replaced })
	if names, _ := file.Names(t.Context()); !errors.Is(err, replaced) || !slices.Equal(names, []string{"mat_b"}) {
		t.Errorf("got %v and the tables %v", err, names)
	}
}

func TestRemovingTheFile(t *testing.T) {
	file := copies.Of(t.TempDir(), "01ABC")
	if filepath.Base(file.Path) != "org_01abc.sqlite" {
		t.Errorf("the file is %s", file.Path)
	}
	if err := file.Remove(); err != nil {
		t.Errorf("without a file: %v", err)
	}
	if err := write(t, file, "mat_a", same(5, 1)); err != nil {
		t.Fatal(err)
	}
	expect(t, file, "mat_a", "[5 1 1]")
	if err := file.Remove(); err != nil {
		t.Error(err)
	}
	if left, err := os.ReadDir(filepath.Dir(file.Path)); len(left) != 0 || err != nil {
		t.Errorf("it left %v, %v", left, err)
	}
}

func TestAFileThatWentAway(t *testing.T) {
	file := newFile(t)
	expect(t, file, "mat_a", "error")
	if err := write(t, file, "mat_a", same(5, 1)); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Dir(file.Path)); err != nil {
		t.Fatal(err)
	}
	expect(t, file, "mat_a", "error")
	if err := write(t, file, "mat_a", same(6, 2)); err != nil {
		t.Fatal(err)
	}
	expect(t, file, "mat_a", "[6 2 2]")
}

func TestOnlyNamesOfOurs(t *testing.T) {
	file := newFile(t)
	for _, name := range []string{"clients", "mat_", "mat_A", `mat_a" (x); drop table "b`, "rollup_a\n", "sqlite_a"} {
		if err := write(t, file, name, same(1, 1)); err == nil {
			t.Errorf("wrote %q", name)
		}
	}
	for _, name := range []string{"", `a", "b`, "a b"} {
		if err := file.Write(t.Context(), "mat_a", []rollup.Column{{Name: name}}, same(1, 1), plenty, anything); err == nil {
			t.Errorf("wrote a column %q", name)
		}
	}
	if copies.CopyName("01ABC") != "mat_01abc" || copies.RollupName("01ABC") != "rollup_01abc" {
		t.Error("the names are not the ones of the application")
	}
}

func TestAPivotIsAnsweredToo(t *testing.T) {
	w := newWorld(t, dbtest.All[0])
	source := rollup.Source{Model: w.model(t), Engine: sqlgen.SQLite}
	own, err := rollup.NewCopy(source)
	if err != nil {
		t.Fatal(err)
	}
	const definition = `{"dimensions": ["country", "paid", "status"], "metrics": ["ticket", "orders", "paid_ticket"]}`
	stored, err := rollup.New(source, parse(t, definition))
	if err != nil {
		t.Fatal(err)
	}
	spec, err := pivot.Parse(decode(t, `{"rows": ["country"], "cols": ["paid"], "values": ["ticket", "orders", "paid_ticket"]}`))
	if err != nil {
		t.Fatal(err)
	}
	options := sqlgen.Options{MaxRows: 100, Rows: sqlgen.EveryRow}
	plan, err := pivot.New(source.Model, spec, sqlgen.SQLite, options)
	if err != nil {
		t.Fatal(err)
	}
	want := w.run(t, plan.Query.SQL, plan.Query.Args...)

	wideCopy, err := own.With(plan.Weights...)
	if err != nil {
		t.Fatal(err)
	}
	wideRollup, err := stored.With(plan.Weights...)
	if err != nil {
		t.Fatal(err)
	}
	for _, table := range []made{
		w.make(t, "copy", copies.CopyName("1"), wideCopy), w.make(t, "rollup", copies.RollupName("1"), wideRollup),
	} {
		answer, reason, err := table.Ask(table.stored, plan.Question, options)
		if err != nil || reason != "" {
			t.Errorf("%s: %q, %v", table.name, reason, err)

			continue
		}
		if got := w.read(t, answer); !w.same(plan.Query.Columns, plan.Question, got, want) {
			t.Errorf("%s\ngot  %v\nwant %v", table.name, got, want)
		}
	}
}
