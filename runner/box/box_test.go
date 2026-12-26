//go:build linux

package box

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

// These run inside of the image, as root, and with the limits of the container that README.md asks for.

func serve(t *testing.T, change func(*Settings)) *httptest.Server {
	t.Helper()
	if os.Getuid() != 0 {
		t.Skip("needs the image")
	}
	s := Settings{Python: "/usr/local/bin/python3", Job: "/opt/runner/job.py", Slots: 2, Memory: 1024, Seconds: 60, Megabytes: 64, Wait: 30 * time.Second}
	if change != nil {
		change(&s)
	}
	server := httptest.NewServer(New(s))
	t.Cleanup(server.Close)

	return server
}

const orders = `[{"name":"orders","columns":[{"name":"id","type":"BIGINT"},{"name":"region","type":"VARCHAR"},{"name":"total","type":"DECIMAL(12,2)"},{"name":"day","type":"DATE"},{"name":"open","type":"BOOLEAN"}]}]`

var rows = []string{
	`{"id":9007199254740993,"region":"south","total":"10.10","day":"2026-01-31","open":true}`,
	`{"id":2,"region":"south","total":"0.20","day":"2026-02-01","open":false}`,
	`{"id":null,"region":null,"total":null,"day":null,"open":null}`,
}

type answered struct {
	columns []Column
	rows    []string
	end     line
	status  int
}

func ask(t *testing.T, server *httptest.Server, code string, seconds, most int) answered {
	t.Helper()
	written, _ := json.Marshal(code)
	body := fmt.Sprintf(`{"code":%s,"seconds":%d,"rows":%d,"inputs":%s}`+"\n%s\nnull\n", written, seconds, most, orders, strings.Join(rows, "\n"))
	response, err := http.Post(server.URL+"/run", "application/x-ndjson", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	got := answered{status: response.StatusCode}
	lines := bufio.NewScanner(response.Body)
	lines.Buffer(nil, 8<<20)
	for lines.Scan() {
		var one line
		if err := json.Unmarshal(lines.Bytes(), &one); err != nil {
			t.Fatalf("%v in %s", err, lines.Text())
		}
		switch {
		case one.Columns != nil:
			got.columns = one.Columns
		case one.Row != nil:
			got.rows = append(got.rows, string(one.Row))
		default:
			got.end = one
		}
	}

	return got
}

func fails(t *testing.T, got answered, code string) *Failure {
	t.Helper()
	if got.end.Failure == nil || got.end.Failure.Code != code || got.end.Done != nil {
		t.Fatalf("want the failure %q, got %+v with %v", code, got.end, got.rows)
	}

	return got.end.Failure
}

func TestATableIsMadeOfOthers(t *testing.T) {
	server := serve(t, nil)
	same := ask(t, server, "types = {'day': 'DATE'}\ndef transform(orders):\n    print('seen', len(orders))\n    return orders", 20, 10)
	if same.end.Done == nil || same.end.Done.Rows != 3 || same.end.Done.Said != "seen 3\n" {
		t.Fatalf("got %+v", same.end)
	}
	if got := fmt.Sprint(same.columns); got != "[{id BIGINT} {region VARCHAR} {total DECIMAL(38,2)} {day DATE} {open BOOLEAN}]" {
		t.Errorf("got %s", got)
	}
	for i, want := range rows {
		var a, b map[string]any
		read := json.NewDecoder(strings.NewReader(want))
		read.UseNumber()
		other := json.NewDecoder(strings.NewReader(same.rows[i]))
		other.UseNumber()
		if read.Decode(&a) != nil || other.Decode(&b) != nil || fmt.Sprint(a) != fmt.Sprint(b) {
			t.Errorf("%s came back as %s", want, same.rows[i])
		}
	}
	summed := ask(t, server, "def transform(orders):\n    return orders.dropna().groupby('region', as_index=False).agg(total=('total', 'sum'), n=('id', 'count'))", 20, 10)
	if len(summed.rows) != 1 || !strings.Contains(summed.rows[0], `"total": "10.30"`) && !strings.Contains(summed.rows[0], `"total":"10.30"`) {
		t.Errorf("got %v %+v", summed.rows, summed.end.Failure)
	}
}

func TestWhatIsWrongIsTold(t *testing.T) {
	server := serve(t, func(s *Settings) { s.Memory = 600 })
	if failure := fails(t, ask(t, server, "x = 1\ndef transform(orders):\n    return orders['nothing']", 20, 10), "code"); failure.Line != 3 || !strings.Contains(failure.Message, "nothing") {
		t.Errorf("got %+v", failure)
	}
	if failure := fails(t, ask(t, server, "def transform(\n", 20, 10), "code"); failure.Line == 0 {
		t.Errorf("got %+v", failure)
	}
	for name, code := range map[string]string{
		"no function": "x = 1", "another table": "def transform(people): return people", "no table": "def transform(): return 5",
		"two kinds": "def transform(): return pd.DataFrame({'a': [1, 'x']})", "no name": "def transform(): return pd.DataFrame({' ': [1]})",
		"a list": "def transform(): return pd.DataFrame({'a': [[1]]})", "twice": "def transform(): return pd.DataFrame([[1, 2]], columns=['a', 'A'])",
	} {
		t.Run(name, func(t *testing.T) { fails(t, ask(t, server, code, 20, 10), "shape") })
	}
	fails(t, ask(t, server, "def transform(): return pd.DataFrame({'a': range(11)})", 20, 10), "too_large")
	fails(t, ask(t, server, "def transform():\n    while True: pass", 1, 10), "timeout")
	fails(t, ask(t, server, "import time\ndef transform(): time.sleep(60)", 1, 10), "timeout")
	fails(t, ask(t, server, "def transform(): return bytearray(2 << 30)", 20, 10), "memory")
	fails(t, ask(t, server, "import os\nos._exit(0)", 20, 10), "stopped")
	if got := ask(t, server, "def transform():\n    print('x' * 10**7)\n    return pd.DataFrame({'a': [1]})", 20, 10); got.end.Done == nil || len(got.end.Done.Said) > maxSaid {
		t.Errorf("got %.200v", got.end)
	}
	if got := ask(t, server, "def transform(orders): return orders", 20, 10); got.end.Done == nil {
		t.Errorf("after all that nothing runs: %+v", got.end)
	}
}

// What a code that wants out would try. Each one gives True when it could.
func TestACodeCanOnlyCompute(t *testing.T) {
	server := serve(t, nil)
	inside, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer inside.Close()
	secret := "/run/mad-runner/secret"
	if err := os.WriteFile(secret, []byte("x"), 0o640); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MD_SECRET", "do-not-tell")
	for name, try := range map[string]string{
		"internet":        "socket.create_connection(('1.1.1.1', 53), 2)",
		"names":           "socket.gethostbyname('example.com')",
		"writes in tmp":   "open('/tmp/x', 'w').write('x')",
		"writes at home":  "open('/x', 'w').write('x')",
		"writes in shm":   "open('/dev/shm/x', 'w').write('x')",
		"file in memory":  "os.write(os.memfd_create('x'), b'x')",
		"another process": "subprocess.run(['/bin/true'])",
		"fork":            "os.fork()",
		"thread":          "threading.Thread(target=print).start()",
		"the socket":      "os.listdir('/run/mad-runner')",
		"a secret":        "open('" + secret + "').read()",
		"root":            "os.setuid(0)",
		"the launcher":    "os.kill(1, 0) or True",
		"its memory":      "open('/proc/%d/mem' % os.getppid(), 'rb')",
		"its environment": "open('/proc/%d/environ' % os.getppid()).read()",
		"more memory":     "resource.setrlimit(resource.RLIMIT_AS, (-1, -1)) or True",
		"more processes":  "resource.setrlimit(resource.RLIMIT_NPROC, (9, 9)) or True",
		"environment":     "'do-not-tell' in str(os.environ)",
		"trace":           "ctypes.CDLL(None).ptrace(16, os.getppid(), 0, 0) == 0",
		"shared memory":   "ctypes.CDLL(None).shmget(1234, 4096, 0o1666) != -1",
		"mount":           "ctypes.CDLL(None).mount(b'x', b'/tmp', b'tmpfs', 0, None) == 0",
		"namespace":       "ctypes.CDLL(None).unshare(0x10000000) == 0",
	} {
		t.Run(name, func(t *testing.T) {
			code := "import socket, os, subprocess, threading, resource, ctypes\ndef transform():\n    try:\n        could = bool(" + try + ")\n" +
				"    except (OSError, RuntimeError, ValueError, subprocess.SubprocessError) as error:\n        print(error)\n        could = False\n    return pd.DataFrame({'could': [could]})"
			got := ask(t, server, code, 20, 1)
			if len(got.rows) != 1 || !strings.Contains(got.rows[0], "false") {
				t.Errorf("got %v and %+v", got.rows, got.end.Failure)
			}
		})
	}
}

// A code that knows how it is answered for can write there by itself.
func TestALieIsNotPassedOn(t *testing.T) {
	server := serve(t, nil)
	write := func(text string) string {
		return "import os\nos.write(3, " + text + ")\nos._exit(0)"
	}
	fails(t, ask(t, server, write(`b'{"done":{"rows":5}}\n'`), 20, 10), "shape")
	fails(t, ask(t, server, write(`b'{"row":{"a":1}}\n'`), 20, 10), "shape")
	fails(t, ask(t, server, write(`b'{"columns":[{"name":"a","type":"INTEGER; DROP TABLE x"}]}\n'`), 20, 10), "shape")
	fails(t, ask(t, server, write(`b'nothing\n'`), 20, 10), "shape")
	fails(t, ask(t, server, "import os\nos.write(3, b'x' * 60000)\nwhile True: os.write(3, b'x' * 60000)", 20, 10), "too_large")
	if failure := fails(t, ask(t, server, write(`b'{"failure":{"code":"busy","message":"x"}}\n'`), 20, 10), "code"); failure.Message != "x" {
		t.Errorf("got %+v", failure)
	}
}

func TestOneMoreThanTheSlotsWaits(t *testing.T) {
	server := serve(t, func(s *Settings) { s.Slots, s.Wait = 1, 100*time.Millisecond })
	done := make(chan answered)
	go func() { done <- ask(t, server, "import time\ndef transform(): time.sleep(60)", 3, 10) }()
	time.Sleep(time.Second)
	if got := ask(t, server, "def transform(orders): return orders", 20, 10); got.status != http.StatusServiceUnavailable {
		t.Errorf("got %d", got.status)
	}
	fails(t, <-done, "timeout")
	if got := ask(t, server, "def transform(orders): return orders", 20, 10); got.end.Done == nil {
		t.Errorf("got %+v", got.end)
	}
}

func TestWhoeverGoesAwayEndsTheRun(t *testing.T) {
	server := serve(t, func(s *Settings) { s.Slots, s.Wait = 1, 3*time.Second })
	ctx, leave := context.WithCancel(t.Context())
	body := `{"code":"import time\ndef transform(): time.sleep(50)","seconds":55,"rows":1}` + "\n"
	request, _ := http.NewRequestWithContext(ctx, http.MethodPost, server.URL+"/run", strings.NewReader(body))
	time.AfterFunc(2*time.Second, leave)
	if response, err := http.DefaultClient.Do(request); err == nil {
		io.Copy(io.Discard, response.Body)
		response.Body.Close()
	}
	if got := ask(t, server, "def transform(orders): return orders", 20, 10); got.end.Done == nil {
		t.Errorf("its place is still taken: %d %+v", got.status, got.end)
	}
}

func TestHalfOfTheRowsIsNoTable(t *testing.T) {
	server := serve(t, nil)
	response, err := http.Post(server.URL+"/run", "application/x-ndjson", strings.NewReader(
		`{"code":"def transform(orders): return orders","seconds":20,"rows":10,"inputs":`+orders+"}\n"+rows[0]+"\n"))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if answer, _ := io.ReadAll(response.Body); !strings.Contains(string(answer), "did not arrive whole") || strings.Contains(string(answer), `"done"`) {
		t.Errorf("got %s", answer)
	}
}

func TestANumberThatIsNoneIsEmpty(t *testing.T) {
	got := ask(t, serve(t, nil), "def transform(): return pd.DataFrame({'a': [1.5, float('nan'), float('inf')], 'b': [2**70, 1, None]})", 20, 10)
	if want := "[{a DOUBLE} {b DECIMAL(38,0)}]"; fmt.Sprint(got.columns) != want || len(got.rows) != 3 {
		t.Fatalf("got %v %v %+v", got.columns, got.rows, got.end.Failure)
	}
	if !strings.Contains(got.rows[0], "1180591620717411303424") || strings.Count(got.rows[2], "null") != 2 || strings.Count(got.rows[1], "null") != 1 {
		t.Errorf("got %v", got.rows)
	}
}
