package feature_test

import (
	"encoding/json/v2"
	"net/http"
	"testing"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"

	"app/models"
	"app/tests"
)

func TestTheInventoryFollowsOnlyWhatStillReachesSomebody(t *testing.T) {
	const inventory = "/api/v1/organizations/current/data-access-inventory"

	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	eva := tests.Join(t, client, "eva@example.com", models.Editor, &ana.Organization)
	bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	owner := client.WithToken(ana.Token)
	refused(t, client.WithToken(eva.Token).Get(inventory), http.StatusForbidden, "auth.forbidden")

	one := makes(t, client, ana, xrays, map[string]any{"datasource": explored(t, client, ana).ULID, "table": "orders"})
	owner.PostJSON("/api/v1/dashboards/"+one.Data.ULID+"/publish", nil).AssertOK()
	board := boardOf(t, client, one)
	now := date.Now(client.Context())
	for token, values := range map[string]db.Values{
		"a": {"enabled": true}, "b": {"enabled": false}, "c": {"enabled": true, "revoked_at": now},
	} {
		values["token"], values["organization_id"], values["dashboard_id"] = token, ana.Organization.ID, board.ID
		insert(t, client, "public_links", values)
	}
	for ulid, values := range map[string]db.Values{
		"01k00000000000000000000001": {"enabled": true},
		"01k00000000000000000000002": {"enabled": false},
		"01k00000000000000000000003": {"enabled": true, "deleted_at": now},
	} {
		values["ulid"], values["organization_id"], values["dashboard_id"] = ulid, ana.Organization.ID, board.ID
		values["schedule_kind"], values["hour"], values["recipients"] = "daily", 8, `[]`
		values["timezone"] = "UTC"
		insert(t, client, "dashboard_subscriptions", values)
	}
	insert(t, client, "embed_tokens", db.Values{
		"jti": "a", "organization_id": ana.Organization.ID, "dashboard_id": board.ID,
		"dashboard_version_id": *board.PublishedVersionID, "expires_at": now.Add(time.Hour), "created_at": now,
	})

	type answer struct {
		Data struct {
			Connections []struct {
				Models       []struct{} `json:"models"`
				Analyses     []struct{} `json:"analyses"`
				Publications []struct {
					Incomplete    bool `json:"incomplete"`
					PublicLinks   int  `json:"publicLinks"`
					EmbedTokens   int  `json:"embedTokens"`
					Subscriptions int  `json:"subscriptions"`
				} `json:"publications"`
			} `json:"connections"`
			Issues []struct {
				Reason string `json:"reason"`
			} `json:"publicationIssues"`
			Unavailable int `json:"unavailableDestinations"`
		} `json:"data"`
	}
	read := func(as tests.Person) (got answer) {
		t.Helper()
		if err := json.Unmarshal([]byte(client.WithToken(as.Token).Get(inventory).AssertOK().Body), &got); err != nil {
			t.Fatal(err)
		}

		return got
	}

	got := read(ana).Data
	if len(got.Connections) != 1 || len(got.Connections[0].Publications) != 1 || len(got.Issues) != 0 || got.Unavailable != 0 {
		t.Fatalf("got %+v", got)
	}
	if p := got.Connections[0].Publications[0]; p.Incomplete || p.PublicLinks != 1 || p.EmbedTokens != 1 || p.Subscriptions != 1 {
		t.Errorf("got %+v", p)
	}
	// Not even a number about the dashboards of somebody else.
	if got := read(bia).Data; len(got.Connections) != 0 || len(got.Issues) != 0 || got.Unavailable != 0 {
		t.Errorf("another organization got %+v", got)
	}

	missing := func(why string) {
		t.Helper()
		got := read(ana).Data
		if len(got.Issues) != 1 || got.Issues[0].Reason != "missing_dependency" || !got.Connections[0].Publications[0].Incomplete {
			t.Errorf("%s: got %+v", why, got)
		}
	}
	change(t, client, "datasets", one.Meta.Xray.Dataset, db.Values{"deleted_at": now})
	missing("a model in the trash")
	change(t, client, "datasets", one.Meta.Xray.Dataset, db.Values{"deleted_at": nil})

	version := db.Table("dashboard_versions").WhereEq("id", *board.PublishedVersionID)
	stored, err := version.Pluck[string](client.Context(), "snapshot")
	if err != nil {
		t.Fatal(err)
	}
	var snapshot map[string]any
	if err := json.Unmarshal([]byte(stored[0]), &snapshot); err != nil {
		t.Fatal(err)
	}
	snapshot["layout"] = map[string]any{"tabs": []any{}, "items": []any{
		map[string]any{"widget": "01k00000000000000000000009", "x": 0, "y": 0, "w": 4, "h": 4},
	}}
	changed, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := version.Update(client.Context(), db.Values{"snapshot": string(changed)}); err != nil {
		t.Fatal(err)
	}
	missing("a widget that the version did not keep")
}
