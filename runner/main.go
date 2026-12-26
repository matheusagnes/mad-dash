// mad-runner runs the Python that somebody wrote, on the rows that it is given, and gives back the
// ones that it makes. It has no network, no disk and no secret, and neither does what it runs.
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

	"runner/box"
)

func main() {
	var s box.Settings
	socket := flag.String("socket", "/run/mad-runner/runner.sock", "where to answer")
	group := flag.Int("group", 10001, "who may ask: the group of the server")
	flag.StringVar(&s.Python, "python", "/usr/local/bin/python3", "the interpreter")
	flag.StringVar(&s.Job, "job", "/opt/runner/job.py", "what gets the rows ready for the code")
	flag.IntVar(&s.Slots, "slots", 2, "how many run at the same time")
	flag.IntVar(&s.Memory, "memory", 1024, "megabytes for each one")
	flag.IntVar(&s.Seconds, "seconds", 300, "how long one may take, when it asks for that much")
	flag.IntVar(&s.Megabytes, "megabytes", 512, "how much one may answer")
	flag.DurationVar(&s.Wait, "wait", 30*time.Second, "how long one waits for its turn")
	flag.Parse()
	if err := serve(s, *socket, *group); err != nil {
		log.Fatal(err)
	}
}

func serve(s box.Settings, socket string, group int) error {
	if os.Getuid() != 0 {
		return errors.New("each code runs as a user of its own, and only root can choose it: run this in its container")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := os.Remove(socket); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	syscall.Umask(0o177) // it is nobody's until the group is right
	listener, err := net.Listen("unix", socket)
	if err != nil {
		return err
	}
	syscall.Umask(0o077)
	if err := errors.Join(os.Chown(socket, 0, group), os.Chmod(socket, 0o660)); err != nil {
		return err
	}
	server := &http.Server{Handler: box.New(s), ReadHeaderTimeout: 10 * time.Second, BaseContext: func(net.Listener) context.Context { return ctx }}
	go func() {
		<-ctx.Done()
		server.Close()
	}()
	if err := server.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
		return err
	}

	return nil
}
