// Package tests starts the application for tests.
package tests

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/console"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/web"

	"app/bootstrap"
	"app/services"
)

// Server is the PostgreSQL server the tests use, or "" for SQLite. The user has to be
// allowed to create databases. It is not a variable: go test only notices, and runs again
// for, what is read while a test runs.
func Server() string { return os.Getenv("MD_TEST_POSTGRES") }

// New starts the application with an empty database of its own. Variables are the ones
// an installation would set.
func New(t testing.TB, variables map[string]string) *laraveltest.Client {
	t.Helper()
	empty, err := migrated()
	if err != nil {
		t.Fatal(err)
	}
	database := ""
	if Server() != "" {
		database = clone(t, empty.name)
	} else {
		path := filepath.Join(t.TempDir(), "app.sqlite")
		if err := os.WriteFile(path, empty.file, 0o600); err != nil {
			t.Fatal(err)
		}
		database = "sqlite:" + path
	}
	client := laraveltest.New(t, options(database, variables))
	in := services.From(client.Context())
	t.Cleanup(in.Databases.Close) // the pools of a test would stay for minutes
	in.Sender = in.Sender.Through(func(next http.RoundTripper) http.RoundTripper { return inside{next} })
	in.Models.HTTP.Transport = inside{in.Models.HTTP.Transport}

	return client
}

// inside keeps the messages of a test in this machine.
type inside struct{ next http.RoundTripper }

func (i inside) RoundTrip(r *http.Request) (*http.Response, error) {
	if ip := net.ParseIP(r.URL.Hostname()); ip == nil || !ip.IsLoopback() {
		return nil, errors.New("a test tried to reach " + r.URL.Hostname())
	}

	return i.next.RoundTrip(r)
}

func options(database string, variables map[string]string) laravel.Options {
	return bootstrap.OptionsFrom(config.NewEnv(map[string]string{
		"APP_ENV":          "testing",
		"APP_KEY":          "base64:MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=",
		"APP_URL":          "http://localhost",
		"DATABASE_URL":     database,
		"CACHE_STORE":      "array",
		"QUEUE_CONNECTION": "sync",
		"MAIL_MAILER":      "array",
		"BCRYPT_ROUNDS":    "4",
	}).With(variables))
}

// Routes are the ones of the application.
func Routes(t testing.TB) []web.Route {
	t.Helper()
	app, err := laravel.New(options("sqlite::memory:", nil))
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()

	return app.Routes()
}

type template struct {
	file []byte // SQLite
	name string // PostgreSQL
}

// migrated runs the migrations once for all the tests of a package: they take longer
// than a test.
var migrated = sync.OnceValues(func() (template, error) {
	if Server() != "" {
		name := unique("template")

		return template{name: name}, on("CREATE DATABASE "+name, func() error { return migrate(address(name)) })
	}

	directory, err := os.MkdirTemp("", "mad-dash-tests")
	if err != nil {
		return template{}, err
	}
	defer os.RemoveAll(directory)
	path := filepath.Join(directory, "app.sqlite")
	if err := migrate("sqlite:" + path); err != nil {
		return template{}, err
	}
	file, err := os.ReadFile(path)

	return template{file: file}, err
})

func migrate(database string) error {
	app, err := laravel.New(options(database, nil))
	if err != nil {
		return err
	}
	defer app.Close()

	return app.Call(context.Background(), console.New(strings.NewReader(""), io.Discard, io.Discard), "migrate")
}

// clone is quick, and PostgreSQL allows one copy of a template at a time.
func clone(t testing.TB, template string) string {
	t.Helper()
	copying.Lock()
	defer copying.Unlock()
	name := unique("test")
	if err := on("CREATE DATABASE "+name+" TEMPLATE "+template, nil); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := on("DROP DATABASE "+name+" WITH (FORCE)", nil); err != nil {
			t.Error(err)
		}
	})

	return address(name)
}

var copying sync.Mutex

// on runs a statement on the server itself.
func on(statement string, then func() error) error {
	app, err := laravel.New(options(Server(), nil))
	if err != nil {
		return err
	}
	defer app.Close()
	if _, err := db.Unprepared(app.Context(context.Background()), statement); err != nil {
		return err
	}
	if then == nil {
		return nil
	}

	return then()
}

func unique(kind string) string { return "mad_dash_" + kind + "_" + strings.ToLower(rand.Text()[:12]) }

func address(database string) string {
	server, err := url.Parse(Server())
	if err != nil {
		return Server()
	}
	server.Path = "/" + database

	return server.String()
}
