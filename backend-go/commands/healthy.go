package commands

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"time"

	"go.laravel.com/config"
	"go.laravel.com/console"
)

// Healthy is for the container, which has no other program to ask with.
type Healthy struct{}

func (*Healthy) Name() string        { return "mad-dash:healthy" }
func (*Healthy) Description() string { return "Fail unless the server of this machine answers" }

func (*Healthy) Run(ctx context.Context, _ *console.Console) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	address := net.JoinHostPort("127.0.0.1", strconv.Itoa(config.From(ctx).Server.Port))
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+address+"/api/v1/health", nil)
	if err != nil {
		return err
	}
	response, err := http.DefaultClient.Do(r)
	if err != nil {
		return console.Exit(1)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("the server answered %s", response.Status)
	}

	return nil
}
