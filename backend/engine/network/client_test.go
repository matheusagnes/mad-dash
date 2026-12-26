package network

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestClientOnlyGoesWhereTheGuardAllows(t *testing.T) {
	t.Parallel()
	secret := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("the redirect was followed") }))
	defer secret.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/away":
			http.Redirect(w, r, secret.URL, http.StatusFound)
		case "/slow":
			select {
			case <-r.Context().Done():
			case <-time.After(5 * time.Second):
			}
		case "/fits":
			w.Write(bytes.Repeat([]byte("a"), MaxAnswer))
		case "/long":
			w.Write(bytes.Repeat([]byte("a"), MaxAnswer+1))
		}
	}))
	defer server.Close()
	client := Client(&Guard{}, 300*time.Millisecond)

	response, err := client.Get(server.URL + "/away")
	if err != nil || response.StatusCode != http.StatusFound {
		t.Fatalf("%v, %v", response, err)
	}
	response.Body.Close()
	if response, err := client.Get(server.URL + "/slow"); err == nil {
		response.Body.Close()
		t.Error("waited for a slow answer")
	}
	for path, want := range map[string]error{"/fits": nil, "/long": ErrTooLong} {
		response, err := client.Get(server.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		content, err := io.ReadAll(response.Body)
		response.Body.Close()
		if !errors.Is(err, want) || len(content) != MaxAnswer {
			t.Errorf("%s: read %d bytes, %v", path, len(content), err)
		}
	}
	if response, err := Client(&Guard{BlockPrivate: true}, time.Second).Get(server.URL + "/fits"); !errors.Is(err, ErrPrivate) {
		if err == nil {
			response.Body.Close()
		}
		t.Errorf("connected to this machine: %v", err)
	}
}
