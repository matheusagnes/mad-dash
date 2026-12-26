package keeper

import (
	"encoding/json"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The real engine only gets stuck one of some hundred times. This one does when it is asked to,
// and tells in the folder how many times that was.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == "read" {
		pretend(os.Args[2:])
	}
	os.Exit(m.Run())
}

func pretend(args []string) {
	flags := flag.NewFlagSet("read", flag.ExitOnError)
	flags.Bool("child", true, "")
	folder, socket := flags.String("folder", "", ""), flags.String("socket", "", "")
	for _, name := range []string{"extensions", "temporary", "disk", "memory", "timeout"} {
		flags.String(name, "", "")
	}
	flags.Parse(args)
	stuck := filepath.Join(*folder, "stuck")
	listener, err := net.Listen("unix", *socket)
	if err != nil {
		panic(err)
	}
	http.HandleFunc("GET /healthy", func(w http.ResponseWriter, r *http.Request) {})
	http.HandleFunc("POST /query", func(w http.ResponseWriter, r *http.Request) {
		var asked struct {
			SQL string `json:"sql"`
		}
		json.NewDecoder(r.Body).Decode(&asked)
		if asked.SQL == "endless" {
			time.Sleep(500 * time.Millisecond)
			before, _ := os.ReadFile(stuck)
			os.WriteFile(stuck, append(before, 'x'), 0o600)
			fail(w, http.StatusGatewayTimeout, "timeout", "The query did not stop.")
			http.NewResponseController(w).Flush()
			os.Exit(1)
		}
		if _, err := os.Stat(stuck); err != nil {
			select {} // it would take longer than the other
		}
		fmt.Fprint(w, `{"rows": [["good"]]}`)
	})
	panic(http.Serve(listener, nil))
}

// Whoever got the engine stuck is told, and is not asked again. The others only wait.
func TestTheOthersAreAskedAgainWhenOneGetsTheEngineStuck(t *testing.T) {
	program, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	i := install(t, func(s *Settings) { s.Program = program })
	folder := i.lake(one).Published()
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, "catalog.sqlite"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	ask := func(statement string) chan string {
		answer := make(chan string, 1)
		go func() {
			status, body, err := i.post(t.Context(), one, "query", map[string]any{"sql": statement})
			answer <- fmt.Sprint(status, " ", body, err)
		}()

		return answer
	}
	good, other := ask("good"), ask("good")
	time.Sleep(200 * time.Millisecond)
	if got := <-ask("endless"); !strings.Contains(got, "504") || !strings.Contains(got, `"timeout"`) {
		t.Errorf("the one that got stuck was told %s", got)
	}
	for _, answer := range []chan string{good, other} {
		if got := <-answer; !strings.Contains(got, `200 {"rows": [["good"]]}`) {
			t.Errorf("another one was told %s", got)
		}
	}
	if times, _ := os.ReadFile(filepath.Join(folder, "stuck")); len(times) != 1 {
		t.Errorf("it got stuck %d times", len(times))
	}
}
