// mad-lake answers queries about the published tables of one organization, on a socket. It
// needs no network and no secret, and has none.
package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"lake/engine"
)

func main() {
	folder := flag.String("folder", "", "the published tables")
	socket := flag.String("socket", "", "where to answer")
	extensions := flag.String("extensions", "/opt/duckdb", "the extensions of DuckDB")
	temporary := flag.String("temporary", os.TempDir(), "where large queries write")
	disk := flag.String("disk", "1GB", "what they may write")
	memory := flag.String("memory", "256MB", "what DuckDB may use")
	queries := flag.Int("queries", 4, "how many run at the same time")
	timeout := flag.Duration("timeout", 15*time.Second, "how long a query may take")
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	reader, err := engine.Open(ctx, engine.Options{
		Folder: *folder, Extensions: *extensions, Temporary: *temporary, Disk: *disk, Memory: *memory,
		Queries: *queries, Wait: 5 * time.Second, Bytes: 32 << 20,
	})
	if err != nil {
		log.Fatal(err)
	}
	defer reader.Close()
	// One is left behind by a process that was killed.
	if err := os.Remove(*socket); err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Fatal(err)
	}
	listener, err := net.Listen("unix", *socket)
	if err != nil {
		log.Fatal(err)
	}
	server := &http.Server{Handler: engine.Handler(reader, *timeout), ReadHeaderTimeout: 5 * time.Second}
	go func() {
		<-ctx.Done()
		waiting, cancel := context.WithTimeout(context.Background(), *timeout)
		defer cancel()
		server.Shutdown(waiting)
	}()
	if err := server.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}
