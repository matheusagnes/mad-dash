package keeper

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	_ "github.com/duckdb/duckdb-go/v2"

	"lake/engine"
)

const (
	one   = "01JZZZZZZZZZZZZZZZZZZZZZZ1"
	two   = "01JZZZZZZZZZZZZZZZZZZZZZZ2"
	three = "01JZZZZZZZZZZZZZZZZZZZZZZ3"
)

type installation struct {
	*Keeper
	url string
}

func install(t *testing.T, change ...func(*Settings)) *installation {
	t.Helper()
	program := os.Getenv("MD_LAKE_COMMAND")
	if program == "" {
		t.Skip("MD_LAKE_COMMAND is the engine")
	}
	s := Settings{
		Program: program, Root: t.TempDir(), Extensions: os.Getenv("MD_LAKE_EXTENSIONS"), Temporary: t.TempDir(),
		Disk: 800, Readers: 3, Writers: 2, Memory: "128MB", WriterMemory: "256MB", Timeout: 5 * time.Second, Wait: 200 * time.Millisecond, Idle: time.Minute,
	}
	if store, err := engine.ReadStore(os.Getenv); err != nil {
		t.Fatal(err)
	} else if store != nil {
		// The names of the lakes are the same in every test.
		s.Environment = append(s.Environment, "MD_LAKE_S3_PREFIX="+rand.Text())
		for _, name := range engine.StoreVariables {
			if value := os.Getenv(name); value != "" && name != "MD_LAKE_S3_PREFIX" && name != engine.OwnerVariable {
				s.Environment = append(s.Environment, name+"="+value)
			}
		}
		owner, err := Installation(s.Root)
		if again, _ := Installation(s.Root); err != nil || owner == "" || again != owner {
			t.Fatalf("the installation is %q, and then %q (%v)", owner, again, err)
		}
		s.Environment = append(s.Environment, engine.OwnerVariable+"="+owner)
	}
	for _, one := range change {
		one(&s)
	}
	k := New(s)
	server := httptest.NewServer(k.Handler())
	t.Cleanup(func() {
		server.Close()
		k.Close()
	})

	return &installation{k, server.URL}
}

func (i *installation) post(ctx context.Context, lake, what string, body any) (int, string, error) {
	text, err := json.Marshal(body)
	if err != nil {
		return 0, "", err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, i.url+"/lakes/"+lake+"/"+what, bytes.NewReader(text))
	if err != nil {
		return 0, "", err
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return 0, "", err
	}
	defer response.Body.Close()
	answer, err := io.ReadAll(response.Body)

	return response.StatusCode, string(answer), err
}

func (i *installation) asks(t *testing.T, lake, statement string, status int, has string) {
	t.Helper()
	got, body, err := i.post(t.Context(), lake, "query", map[string]any{"sql": statement, "limit": 10})
	if err != nil || got != status || !strings.Contains(body, has) || strings.Contains(body, i.settings.Root) {
		t.Errorf("%s in %s gave %d %s (%v)", statement, lake, got, body, err)
	}
}

// publish puts one table with one text in a lake.
func (i *installation) publish(t *testing.T, lake, text string) {
	t.Helper()
	run := "run-" + text
	folder := i.lake(lake).Arrivals(run)
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("duckdb", "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(fmt.Sprintf("COPY (SELECT '%s' AS text) TO '%s' (FORMAT json, COMPRESSION gzip)", text, filepath.Join(folder, "1.json.gz"))); err != nil {
		t.Fatal(err)
	}
	status, body, err := i.post(t.Context(), lake, "order", engine.Order{Deliver: &engine.Delivery{
		Run: run, Table: "words", Mode: engine.Replace, Columns: []engine.Field{{Name: "text", Type: "VARCHAR"}}, Files: []string{"1.json.gz"},
	}})
	if err != nil || status != 200 || !strings.Contains(body, `"published":true`) {
		t.Fatalf("%d %s (%v)", status, body, err)
	}
}

const words = "SELECT text FROM words"

func TestEachOrganizationHasItsOwnEngine(t *testing.T) {
	i := install(t)
	i.asks(t, one, words, 404, `"empty"`)
	i.publish(t, one, "first")
	i.publish(t, two, "second")
	i.asks(t, one, words, 200, `[["first"]]`)
	i.asks(t, two, words, 200, `[["second"]]`)
	i.asks(t, one, "SELECT * FROM read_parquet('"+i.lake(two).Published()+"/files/**')", 422, `"refused"`)
	i.asks(t, one, "SELECT nothing FROM words", 422, `"failed"`)
	i.publish(t, one, "third")
	i.asks(t, one, words, 200, `[["third"]]`)

	for _, lake := range []string{"..", "x", one + "1", "..%2F" + one[:24]} {
		if status, body, err := i.post(t.Context(), lake, "query", map[string]any{"sql": words}); err != nil || status < 400 || status >= 500 {
			t.Errorf("%s gave %d %s (%v)", lake, status, body, err)
		}
	}
	status, body, err := i.post(t.Context(), one, "order", engine.Order{Deliver: &engine.Delivery{Run: "../x", Table: "words", Mode: engine.Replace}})
	if err != nil || status != 422 || !strings.Contains(body, `"refused"`) {
		t.Errorf("an order that is not allowed gave %d %s (%v)", status, body, err)
	}
	if status, body, err := i.post(t.Context(), one, "order", engine.Order{Tidy: &engine.Tidying{}}); err != nil || status != 200 {
		t.Errorf("%d %s (%v)", status, body, err)
	}
}

func TestAnEngineThatDiedIsStartedAgain(t *testing.T) {
	i := install(t)
	i.publish(t, one, "first")
	i.asks(t, one, words, 200, "first")
	before := i.readers[one].command.Process
	before.Kill()
	i.asks(t, one, words, 200, "first")
	if i.readers[one].command.Process.Pid == before.Pid {
		t.Error("it is the same process")
	}

	// In the middle of a query, whoever asked is told if it cannot be asked again.
	done := make(chan string)
	go func() {
		_, body, _ := i.post(t.Context(), one, "query", map[string]any{"sql": "SELECT count(*) FROM range(1000000000000) WHERE md5(range::VARCHAR) = 'x'"})
		done <- body
	}()
	for range 2 {
		time.Sleep(700 * time.Millisecond)
		i.mu.Lock()
		if now := i.readers[one]; now != nil && now.command != nil {
			now.command.Process.Kill()
		}
		i.mu.Unlock()
	}
	if body := <-done; !strings.Contains(body, `"stopped"`) {
		t.Errorf("got %s", body)
	}
	i.asks(t, one, words, 200, "first")
}

// DuckDB may not stop this one, and then the engine ends with it.
func TestAQueryWithoutAnEndDoesNotKeepTheEngine(t *testing.T) {
	i := install(t, func(s *Settings) { s.Timeout = time.Second })
	i.publish(t, one, "x")
	for _, what := range []string{"*", "count(*)"} {
		for range 3 {
			started := time.Now()
			status, body, err := i.post(t.Context(), one, "query", map[string]any{
				"sql": "WITH RECURSIVE x AS (SELECT 1 AS a UNION ALL SELECT a + 1 FROM x, range(3)) SELECT " + what + " FROM x", "limit": 20,
			})
			took := time.Since(started).Round(time.Millisecond)
			t.Logf("%s gave %d %.80q in %v", what, status, body, took)
			if err != nil || took > 8*time.Second {
				t.Errorf("it took %v (%v)", took, err)
			}
			i.asks(t, one, words, 200, "x")
		}
	}
}

func TestOnlySomeEnginesRunAtTheSameTime(t *testing.T) {
	i := install(t, func(s *Settings) { s.Readers = 2 })
	for _, lake := range []string{one, two, three} {
		i.publish(t, lake, "x")
	}
	open := func() string {
		i.mu.Lock()
		defer i.mu.Unlock()
		var names []string
		for _, lake := range []string{one, two, three} {
			if i.readers[lake] != nil {
				names = append(names, lake[25:])
			}
		}

		return strings.Join(names, "")
	}
	i.asks(t, one, words, 200, "x")
	i.asks(t, two, words, 200, "x")
	i.asks(t, one, words, 200, "x")
	i.asks(t, three, words, 200, "x")
	if got := open(); got != "13" {
		t.Errorf("the ones that are open are %s, and two was the one that waited the longest", got)
	}

	// Two that are working leave no place for another.
	ctx, stop := context.WithCancel(t.Context())
	var working sync.WaitGroup
	for _, lake := range []string{one, three} {
		working.Go(func() {
			i.post(ctx, lake, "query", map[string]any{"sql": "SELECT count(*) FROM range(1000000000000) WHERE md5(range::VARCHAR) = 'x'"})
		})
	}
	time.Sleep(500 * time.Millisecond)
	i.asks(t, two, words, 503, `"busy"`)
	stop()
	working.Wait()
	i.asks(t, two, words, 200, "x")
}

func TestWhoWaitsForALakeDoesNotKeepTheOthersFromWriting(t *testing.T) {
	i := install(t)
	folder := i.lake(one).Folder
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	lock, err := os.OpenFile(filepath.Join(folder, "writer.lock"), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	var waiting sync.WaitGroup
	for range 3 {
		waiting.Go(func() {
			if status, body, err := i.post(t.Context(), one, "order", engine.Order{Drop: "words"}); err != nil || status != 200 {
				t.Errorf("one that waited gave %d %s (%v)", status, body, err)
			}
		})
	}
	time.Sleep(500 * time.Millisecond)
	ctx, stop := context.WithTimeout(t.Context(), 10*time.Second)
	defer stop()
	if status, body, err := i.post(ctx, two, "order", engine.Order{Drop: "words"}); err != nil || status != 200 {
		t.Errorf("the other lake gave %d %s (%v)", status, body, err)
	}
	lock.Close()
	waiting.Wait()
}

func TestAnEngineThatNobodyUsesEnds(t *testing.T) {
	i := install(t, func(s *Settings) { s.Idle = 300 * time.Millisecond })
	i.publish(t, one, "x")
	i.asks(t, one, words, 200, "x")
	i.mu.Lock()
	used := i.readers[one]
	i.mu.Unlock()
	select {
	case <-used.gone:
	case <-time.After(10 * time.Second):
		t.Fatal("it is still there")
	}
	i.asks(t, one, words, 200, "x")
}

// The parts are of all the engines that may run, and not of the ones that do.
func TestTheDiskIsDivided(t *testing.T) {
	i := install(t, func(s *Settings) { s.Disk, s.Readers, s.Writers = 800, 6, 2 })
	if got := i.share(); got != "100MiB" {
		t.Errorf("each one has %s", got)
	}
	i.publish(t, one, "x")
	i.asks(t, one, "SELECT count(*) FROM range(1000000000) a, range(1000000000) b WHERE a.range * b.range = 7", 422, `"memory"`)
}

func TestALackOfTemporaryDiskIsTold(t *testing.T) {
	for limit, enough := range map[int]bool{8: true, 1 << 40: false} {
		i := install(t, func(s *Settings) { s.Disk = limit })
		response, err := http.Get(i.url + "/healthy")
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		var said struct{ Temporary Room }
		if err := json.NewDecoder(response.Body).Decode(&said); err != nil {
			t.Fatal(err)
		}
		if room := said.Temporary; response.StatusCode != 200 || room.Limit != limit || room.Free == 0 || room.Enough != enough {
			t.Errorf("with a limit of %d it said %d %+v", limit, response.StatusCode, room)
		}
	}
}

// Nothing is left running when the program is killed, however it is.
func TestEnginesEndWithTheProgram(t *testing.T) {
	i := install(t)
	i.publish(t, one, "x")
	socket := filepath.Join(t.TempDir(), "s")
	command := exec.Command(i.settings.Program, "serve", "-root", i.settings.Root, "-socket", socket, "-extensions", i.settings.Extensions, "-temporary", t.TempDir())
	command.Env = i.settings.environment()
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	client := over(socket)
	body, _ := json.Marshal(map[string]any{"sql": words, "limit": 1})
	var err error
	for range 400 {
		var response *http.Response
		if response, err = client.Post("http://lake/lakes/"+one+"/query", "application/json", bytes.NewReader(body)); err == nil {
			response.Body.Close()

			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{socket, i.lake(one).Published(), filepath.Join(i.lake(one).Published(), "catalog.sqlite")} {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm()&0o077 != 0 {
			t.Errorf("others may open %s: %v", filepath.Base(path), info.Mode())
		}
	}
	// The image has no ps.
	if _, err := os.Stat("/proc/self/cmdline"); err != nil {
		t.Skip("there is no /proc here")
	}
	children := func() string {
		var found []string
		paths, _ := filepath.Glob("/proc/[0-9]*/cmdline")
		for _, path := range paths {
			line, _ := os.ReadFile(path)
			if strings.Contains(string(line), i.lake(one).Published()) {
				found = append(found, path)
			}
		}

		return strings.Join(found, " ")
	}
	if children() == "" {
		t.Fatal("no engine was started")
	}
	command.Process.Kill()
	command.Wait()
	for range 200 {
		if children() == "" {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Errorf("%s is still running", children())
}

// A copy of an installation has the same bucket as the real one.
func TestAnEngineThatOnlyReads(t *testing.T) {
	i := install(t)
	i.publish(t, one, "first")
	copied := New(func() Settings { s := i.settings; s.OnlyRead = true; return s }())
	server := httptest.NewServer(copied.Handler())
	defer func() {
		server.Close()
		copied.Close()
	}()
	only := &installation{copied, server.URL}
	only.asks(t, one, words, 200, `[["first"]]`)
	for _, order := range []engine.Order{{Tidy: &engine.Tidying{}}, {Drop: "words"}, {Clear: true}, {Empty: true}, {Move: engine.Disk}} {
		if status, body, err := only.post(t.Context(), one, "order", order); err != nil || status != 422 || !strings.Contains(body, `"refused"`) {
			t.Errorf("%+v gave %d %s (%v)", order, status, body, err)
		}
	}
	i.asks(t, one, words, 200, `[["first"]]`)
}

// Nobody who asks sees that a lake changes its place, and what comes while it does is there after.
func TestMovingWhilePeopleAsk(t *testing.T) {
	i := install(t, func(s *Settings) { s.Wait = 30 * time.Second })
	if len(i.settings.Environment) == 0 {
		t.Skip("MD_LAKE_S3_BUCKET is a store to try")
	}
	i.publish(t, one, "first")
	stop := make(chan struct{})
	var asking sync.WaitGroup
	answers := 0
	asking.Go(func() {
		for {
			select {
			case <-stop:
				return
			default:
			}
			if status, body, err := i.post(context.Background(), one, "query", map[string]any{"sql": words, "limit": 1}); err != nil || status != 200 || !strings.Contains(body, `[["first"]]`) {
				t.Errorf("somebody got %d %s (%v)", status, body, err)

				return
			}
			answers++
		}
	})
	for _, to := range []string{engine.Disk, engine.InStore, engine.InStore} {
		if status, body, err := i.post(t.Context(), one, "order", engine.Order{Move: to}); err != nil || status != 200 {
			t.Errorf("to the %s it gave %d %s (%v)", to, status, body, err)
		}
		if status, body, err := i.post(t.Context(), one, "order", engine.Order{Tidy: &engine.Tidying{}}); err != nil || status != 200 {
			t.Errorf("after that it gave %d %s (%v)", status, body, err)
		}
	}
	close(stop)
	asking.Wait()
	t.Logf("%d answers", answers)

	// A copy that begins in the middle of a move waits for it, and goes to the new place.
	folder := i.lake(two).Arrivals("large")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("duckdb", "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("COPY (SELECT range AS id, md5(range::VARCHAR) AS text FROM range(1000000)) TO '" + filepath.Join(folder, "1.json.gz") + "' (FORMAT json, COMPRESSION gzip)"); err != nil {
		t.Fatal(err)
	}
	if status, body, err := i.post(t.Context(), two, "order", engine.Order{Deliver: &engine.Delivery{Run: "large", Table: "large", Mode: engine.Replace,
		Columns: []engine.Field{{Name: "id", Type: "BIGINT"}, {Name: "text", Type: "VARCHAR"}}, Files: []string{"1.json.gz"}}}); err != nil || status != 200 {
		t.Fatalf("%d %s (%v)", status, body, err)
	}
	moved := make(chan string, 1)
	go func() {
		status, body, err := i.post(context.Background(), two, "order", engine.Order{Move: engine.Disk})
		moved <- fmt.Sprint(status, " ", body, err)
	}()
	for late := time.Now().Add(time.Minute); ; time.Sleep(time.Millisecond) {
		if _, err := os.Stat(filepath.Join(i.lake(two).Published(), "moving.sqlite")); err == nil {
			break
		}
		if time.Now().After(late) {
			t.Fatalf("it never began: %s", <-moved)
		}
	}
	i.publish(t, two, "late")
	select {
	case got := <-moved:
		if !strings.HasPrefix(got, "200 ") {
			t.Errorf("it moved with %s", got)
		}
	case <-time.After(time.Second):
		t.Error("the copy did not wait for the move")
	}
	i.asks(t, two, "SELECT text, (SELECT count(*) FROM large) FROM words", 200, `[["late",1000000]]`)
	written, err := filepath.Glob(filepath.Join(i.lake(two).Published(), "files", "main", "words", "*.parquet"))
	if err != nil || len(written) != 1 {
		t.Errorf("the copy wrote %v in the new place (%v)", written, err)
	}

	i.publish(t, one, "second")
	i.asks(t, one, words, 200, `[["second"]]`)
}
