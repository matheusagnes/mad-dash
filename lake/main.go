// mad-lake keeps copies of data, and answers queries about them. With the files on the disk it
// needs no network and no secret, and has none. The variables MD_LAKE_S3_* say where a bucket is
// for them, and then it talks to that place only.
//
//	mad-lake serve   for a whole installation: it starts the other two when they are needed
//	mad-lake read    answers about the published tables of one organization, on a socket
//	mad-lake write   does one order in the lake of one organization, and ends
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"lake/engine"
	"lake/keeper"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	// The rows of the customers, and the socket that reads them, are only for the user of this
	// process. The server runs as the same one.
	syscall.Umask(0o077)
	roles := map[string]func(context.Context, *flag.FlagSet, []string) error{"serve": serve, "read": read, "write": write}
	if len(os.Args) < 2 || roles[os.Args[1]] == nil {
		log.Fatal("say what to do: serve, read or write")
	}
	if err := roles[os.Args[1]](ctx, flag.NewFlagSet(os.Args[1], flag.ExitOnError), os.Args[2:]); err != nil {
		log.Fatal(err)
	}
}

func serve(ctx context.Context, flags *flag.FlagSet, args []string) error {
	program, err := os.Executable()
	if err != nil {
		return err
	}
	s := keeper.Settings{Program: program}
	flags.StringVar(&s.Root, "root", "/data/lake", "a folder for each organization")
	socket := flags.String("socket", "/data/lake/engine.sock", "where to answer")
	flags.StringVar(&s.Extensions, "extensions", "/opt/duckdb", "the extensions of DuckDB")
	flags.StringVar(&s.Temporary, "temporary", os.TempDir(), "where large queries write. What is left there from before is deleted, unless it is the one of the system")
	flags.IntVar(&s.Disk, "disk", 16384, "how many megabytes they may write, all of them together")
	flags.IntVar(&s.Readers, "readers", 6, "how many organizations can be read at the same time")
	flags.IntVar(&s.Writers, "writers", 2, "how many can be written")
	flags.StringVar(&s.Memory, "memory", "256MB", "what DuckDB may use to read, in each one")
	flags.StringVar(&s.WriterMemory, "writer-memory", "512MB", "and to write")
	flags.DurationVar(&s.Timeout, "timeout", 15*time.Second, "how long a query may take")
	flags.DurationVar(&s.Wait, "wait", 5*time.Second, "how long a question waits when that many are being read")
	flags.DurationVar(&s.Idle, "idle", 5*time.Minute, "how long one that nobody uses stays open")
	flags.BoolVar(&s.OnlyRead, "only-read", false, "refuse every order, for a copy of an installation")
	flags.Parse(args)
	if s.Temporary != os.TempDir() {
		// A folder of its own only has what was left by one that was killed.
		if err := empty(s.Temporary); err != nil {
			return err
		}
	}
	// Here too, so that a mistake is told when it starts and not to the first person who asks.
	store, err := engine.ReadStore(os.Getenv)
	if err != nil {
		return err
	}
	if store != nil {
		for _, name := range engine.StoreVariables {
			if value := os.Getenv(name); value != "" && name != engine.OwnerVariable {
				s.Environment = append(s.Environment, name+"="+value)
			}
		}
		owner, err := keeper.Installation(s.Root)
		if err != nil {
			return err
		}
		s.Environment = append(s.Environment, engine.OwnerVariable+"="+owner)
	}
	k := keeper.New(s)
	defer k.Close()

	return answer(ctx, *socket, k.Handler(), s.Timeout)
}

func empty(folder string) error {
	left, err := filepath.Glob(filepath.Join(folder, "lake-*"))
	for _, one := range left {
		err = errors.Join(err, os.RemoveAll(one))
	}

	return err
}

func read(ctx context.Context, flags *flag.FlagSet, args []string) error {
	o := options(flags, "256MB")
	flags.StringVar(&o.Folder, "folder", "", "the published tables")
	socket := flags.String("socket", "", "where to answer")
	flags.IntVar(&o.Queries, "queries", 4, "how many run at the same time")
	timeout := flags.Duration("timeout", 15*time.Second, "how long a query may take")
	child := flags.Bool("child", false, "end when the standard input does")
	flags.Parse(args)
	o.Wait = *timeout // in line is part of it
	var err error
	if o.Store, err = engine.ReadStore(os.Getenv); err != nil {
		return err
	}
	if *child {
		var stop context.CancelFunc
		ctx, stop = context.WithCancel(ctx)
		// Whoever started this has the other end, and even kill -9 closes it.
		go func() {
			io.Copy(io.Discard, os.Stdin)
			stop()
		}()
	}
	reader, err := engine.Open(ctx, *o)
	if err != nil {
		return err
	}
	defer reader.Close()

	return answer(ctx, *socket, engine.Handler(reader, *timeout, func() {
		log.Fatal("a query did not stop, and the engine ends with it")
	}), *timeout)
}

func write(ctx context.Context, flags *flag.FlagSet, args []string) error {
	o := options(flags, "512MB")
	folder := flags.String("folder", "", "the lake of the organization")
	flags.Parse(args)
	var err error
	if o.Store, err = engine.ReadStore(os.Getenv); err != nil {
		return err
	}
	var order engine.Order
	if err := json.NewDecoder(os.Stdin).Decode(&order); err != nil {
		return fmt.Errorf("the order: %w", err)
	}

	return json.NewEncoder(os.Stdout).Encode(engine.Carry(ctx, engine.Lake{Folder: *folder}, *o, order))
}

func options(flags *flag.FlagSet, memory string) *engine.Options {
	o := &engine.Options{Bytes: 32 << 20}
	flags.StringVar(&o.Extensions, "extensions", "/opt/duckdb", "the extensions of DuckDB")
	flags.StringVar(&o.Temporary, "temporary", os.TempDir(), "where large queries write")
	flags.StringVar(&o.Disk, "disk", "1GB", "what they may write")
	flags.StringVar(&o.Memory, "memory", memory, "what DuckDB may use")

	return o
}

// answer serves on a socket until the context ends, and finishes what it is doing.
func answer(ctx context.Context, socket string, handler http.Handler, last time.Duration) error {
	// One is left behind by a process that was killed.
	if err := os.Remove(socket); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	listener, err := net.Listen("unix", socket)
	if err != nil {
		return err
	}
	server := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second}
	ended := make(chan error, 1)
	go func() { ended <- server.Serve(listener) }()
	select {
	case err := <-ended:
		return err
	case <-ctx.Done():
	}
	waiting, cancel := context.WithTimeout(context.Background(), last)
	defer cancel()

	return server.Shutdown(waiting)
}
