package feature_test

import (
	"net/http"
	"strings"
	"testing"

	"go.laravel.com/db"

	"app/tests"
)

func TestAServerWithoutItsCacheIsNotReady(t *testing.T) {
	client := tests.New(t, map[string]string{
		"CACHE_STORE": "redis", "REDIS_HOST": "127.0.0.1", "REDIS_PORT": "1", "REDIS_PASSWORD": "do-not-show",
	})

	outside := client.WithIP("203.0.113.9").Get("/api/v1/ready")
	refused(t, outside, http.StatusServiceUnavailable, "service.not_ready")
	if !strings.HasSuffix(strings.TrimSpace(outside.Body), `"details":[]}}`) {
		t.Errorf("a stranger reads %s", outside.Body)
	}
	inside := client.WithIP("127.0.0.1").Get("/api/v1/ready").AssertStatus(http.StatusServiceUnavailable).Body
	if !strings.Contains(inside, `"cache":{"status":"failed"`) || !strings.Contains(inside, `"database":{"status":"ok"`) {
		t.Errorf("the operator reads %s", inside)
	}
	if strings.Contains(inside, "do-not-show") {
		t.Errorf("the password of the cache is in the answer: %s", inside)
	}
	client.Get("/api/v1/health").AssertOK()
}

func TestAServerWithMigrationsLeftKeepsServing(t *testing.T) {
	client := tests.New(t, nil).WithIP("127.0.0.1")
	if _, err := db.Table("migrations").Where("migration", "like", "%go_queue%").Delete(client.Context()); err != nil {
		t.Fatal(err)
	}
	if body := client.Get("/api/v1/ready").AssertOK().Body; !strings.Contains(body, `"detail":"1 pending"`) {
		t.Error(body)
	}
}

func TestOnlyATrustedProxySaysWhoIsCalling(t *testing.T) {
	for name, c := range map[string]struct {
		proxies string
		status  int
	}{
		"nobody is trusted":      {"", http.StatusTooManyRequests},
		"another one is trusted": {"10.9.0.0/16", http.StatusTooManyRequests},
		"the network is trusted": {"192.0.2.7, 10.0.0.0/8", http.StatusUnprocessableEntity},
		"whoever calls":          {"*", http.StatusUnprocessableEntity},
	} {
		t.Run(name, func(t *testing.T) {
			client := tests.New(t, map[string]string{"MD_TRUSTED_PROXIES": c.proxies, "MD_AUTH_PER_MINUTE": "1"}).WithIP("10.1.2.3")
			from := func(visitor string) int {
				return client.WithHeader("X-Forwarded-For", visitor).PostJSON("/api/v1/auth/login", nil).Status
			}
			if status := from("198.51.100.1"); status != http.StatusUnprocessableEntity {
				t.Fatalf("the first attempt got %d", status)
			}
			if status := from("203.0.113.1"); status != c.status {
				t.Errorf("another visitor got %d, want %d", status, c.status)
			}
		})
	}
}
