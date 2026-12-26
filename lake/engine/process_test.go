package engine

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

type process struct {
	command *exec.Cmd
	client  *http.Client
}

// reading is how long a query of these tests may take.
var reading = cmp.Or(os.Getenv("MD_LAKE_TIMEOUT"), "2s")

// start runs the engine that people install.
func start(t *testing.T, folder string, more ...string) *process {
	t.Helper()
	program := os.Getenv("MD_LAKE_COMMAND")
	if program == "" {
		t.Skip("MD_LAKE_COMMAND is the engine")
	}
	socket := filepath.Join(t.TempDir(), "s")
	command := exec.Command(program, append([]string{"read", "-folder", folder, "-socket", socket, "-extensions", os.Getenv("MD_LAKE_EXTENSIONS"),
		"-temporary", t.TempDir(), "-disk", "128MB", "-timeout", reading}, more...)...)
	command.Env = []string{} // it needs nothing from around it
	command.Stderr = os.Stderr
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { command.Process.Kill(); command.Wait() })
	p := &process{command, &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", socket)
		},
	}}}
	for range 400 {
		if response, err := p.client.Get("http://lake/healthy"); err == nil {
			response.Body.Close()

			return p
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("the engine did not answer")

	return nil
}

func (p *process) ask(statement string) (int, string, error) {
	body, _ := json.Marshal(question{SQL: statement, Limit: 1000})
	response, err := p.client.Post("http://lake/query", "application/json", bytes.NewReader(body))
	if err != nil {
		return 0, "", err
	}
	defer response.Body.Close()
	var out bytes.Buffer
	_, err = out.ReadFrom(response.Body)

	return response.StatusCode, out.String(), err
}

// peak is the most memory that the process had, in megabytes.
func (p *process) peak() int {
	status, _ := os.ReadFile(fmt.Sprintf("/proc/%d/status", p.command.Process.Pid))
	kilobytes := 0
	if found := regexp.MustCompile(`VmHWM:\s+(\d+)`).FindSubmatch(status); found != nil {
		fmt.Sscan(string(found[1]), &kilobytes)
	}

	return kilobytes / 1024
}

func TestTheProcess(t *testing.T) {
	p := start(t, world.folder)
	for _, c := range []struct {
		statement string
		status    int
		has       string
	}{
		{"SELECT id, total, sold_at FROM orders WHERE id = 2", 200, `"rows":[[2,3,"2026-01-01T02:00:00Z"]]`},
		{"SELECT * FROM read_csv('/etc/passwd')", 422, `"code":"refused"`},
		{"SELECT nothing FROM orders", 422, `"code":"failed"`},
		{"SELECT list(a.id ORDER BY b.id) FROM orders a, orders b", 422, `"code":"memory"`},
		{"SELECT count(*) FROM range(1000000000) a, range(1000000000) b WHERE a.range * b.range = 7", 422, `"code":"memory"`}, // and no more disk
		{"SELECT count(*) FROM range(1000000000000) WHERE md5(range::VARCHAR) = 'x'", 504, `"code":"timeout"`},
	} {
		status, body, err := p.ask(c.statement)
		if err != nil || status != c.status || !strings.Contains(body, c.has) || strings.Contains(body, world.root) {
			t.Errorf("%s\n\tgot %d %s %v", c.statement, status, body, err)
		}
	}

	p.command.Process.Kill()
	p.command.Wait()
	if status, body, err := start(t, world.folder).ask("SELECT count(*) FROM orders"); err != nil || status != 200 || !strings.Contains(body, "[[4999]]") {
		t.Errorf("after a kill: %d %s %v", status, body, err)
	}
}

// TestNumbers says what the engine costs. It only fails for what the plan would stop with.
func TestNumbers(t *testing.T) {
	if testing.Short() || os.Getenv("MD_LAKE_COMMAND") == "" {
		t.Skip("it makes two million rows")
	}
	folder := filepath.Join(t.TempDir(), "published")
	if err := os.MkdirAll(filepath.Join(folder, "files"), 0o755); err != nil {
		t.Fatal(err)
	}
	loading := time.Now()
	if err := writeTo(folder, `CREATE TABLE sales AS SELECT range AS id, hash(range) % 50000 AS customer, ['SP', 'RS', 'MG', 'BA', 'PR', 'SC', 'RJ'][1 + range % 7] AS state,
		'customer' || range % 50000 || '@example.com' AS email, (range % 100000) / 100.0 AS total, TIMESTAMP '2024-01-01' + INTERVAL (range * 20) SECOND AS sold_at FROM range(2000000)`); err != nil {
		t.Fatal(err)
	}
	t.Logf("write 2,000,000 rows, in a process of its own: %v", time.Since(loading).Round(time.Millisecond))

	const byMonth = "SELECT state, date_trunc('month', sold_at) AS month, sum(total) FROM sales GROUP BY ALL"
	starting := time.Now()
	p := start(t, folder)
	ready := time.Since(starting)
	if status, body, err := p.ask(byMonth); err != nil || status != 200 {
		t.Fatal(status, body, err)
	}
	first := time.Since(starting)
	t.Logf("start: %v; start and first query: %v; memory: %d MB", ready.Round(time.Millisecond), first.Round(time.Millisecond), p.peak())
	if first > 2*time.Second {
		t.Errorf("the first query took %v", first)
	}
	for _, statement := range []string{byMonth, "SELECT customer, count(DISTINCT id), sum(total) FROM sales GROUP BY 1 ORDER BY 3 DESC LIMIT 10", "SELECT * FROM sales WHERE id = 1234567"} {
		times := make([]time.Duration, 5)
		for i := range times {
			from := time.Now()
			if status, body, err := p.ask(statement); err != nil || status != 200 {
				t.Fatal(status, body, err)
			}
			times[i] = time.Since(from)
		}
		t.Logf("median %v: %s", median(times), statement)
	}

	together(t, p, byMonth)
	if p.peak() > 768 {
		t.Errorf("the process had %d MB", p.peak())
	}
}

// together tells how long 20 people wait who ask at the same time.
func together(t *testing.T, p *process, statement string) {
	t.Helper()
	var all sync.WaitGroup
	times := make([]time.Duration, 20)
	for i := range times {
		all.Go(func() {
			from := time.Now()
			if status, body, err := p.ask(statement); err != nil || status != 200 {
				t.Errorf("one of 20 at the same time: %d %s %v", status, body, err)
			}
			times[i] = time.Since(from)
		})
	}
	all.Wait()
	t.Logf("20 at the same time: median %v, slowest %v; memory: %d MB", median(times), slices.Max(times).Round(time.Millisecond), p.peak())
}

func median(times []time.Duration) time.Duration {
	slices.Sort(times)

	return times[len(times)/2].Round(time.Millisecond)
}
