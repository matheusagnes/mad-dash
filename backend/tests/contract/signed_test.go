package contract

import (
	"encoding/json/v2"
	"net/http"
	"strings"
	"testing"

	"go.laravel.com/webtest"

	"app/engine/ordered"
	"app/input"
)

// sign puts the tokens of this server in a request about row policies. PHP signed the
// recorded ones with a key that was not kept. A token that was refused for being old stays:
// it has to be refused here too.
func (c *recorded) sign(t *testing.T) {
	t.Helper()
	const policy = "/row-policy"
	if !strings.Contains(c.Route, policy) || c.Request.Body == nil || c.Response.Body == nil {
		return
	}
	decoded, err := ordered.Decode([]byte(c.Request.Body.Value))
	if err != nil {
		t.Fatal(err)
	}
	body, ok := decoded.(*ordered.Map)
	if !ok {
		return
	}
	put := func(name, stale string, ask func(root string) *webtest.Response) {
		t.Helper()
		if !input.NewData(body).Has(name) || strings.Contains(c.Response.Body.Value, stale) {
			return
		}
		root, _, _ := strings.Cut(c.Request.URI, policy)
		answer, err := ordered.Decode([]byte(ask(root + policy).AssertOK().Body))
		if err != nil {
			t.Fatal(err)
		}
		body.Set(name, input.NewData(answer).String("data."+name))
	}
	put("baseline", "baseline_stale", func(root string) *webtest.Response { return c.start(t).Get(root) })
	if strings.Contains(c.Response.Body.Value, "baseline_stale") {
		return
	}
	put("reviewToken", "review_stale", func(root string) *webtest.Response {
		rules, _ := body.Get("rules")
		baseline, _ := body.Get("baseline")

		return c.start(t).PostJSON(root+"/review", map[string]any{"rules": rules, "baseline": baseline})
	})
	signed, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	c.Request.Body.Value = string(signed)
}

// signSolution puts the token of this server in a request to apply a package, which has to
// be the one of its plan.
func (c *recorded) signSolution(t *testing.T) {
	t.Helper()
	if !strings.HasSuffix(c.Route, "/solution-packages/apply") || c.Response.Status != http.StatusOK {
		return
	}
	plan := *c
	plan.Request.URI = strings.TrimSuffix(c.Request.URI, "apply") + "plan"
	answer, err := ordered.Decode([]byte(c.start(t).Do(plan.request(t)).AssertOK().Body))
	if err != nil {
		t.Fatal(err)
	}
	sent, err := ordered.Decode(c.Request.Parameters)
	if err != nil {
		t.Fatal(err)
	}
	sent.(*ordered.Map).Set("reviewToken", input.NewData(answer).String("data.reviewToken"))
	if c.Request.Parameters, err = json.Marshal(sent); err != nil {
		t.Fatal(err)
	}
}
