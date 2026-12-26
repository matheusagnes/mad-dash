package scim

import (
	"errors"
	"net/url"
	"strings"
	"testing"
)

func object(t *testing.T, text string) Object {
	t.Helper()
	read, err := ReadObject([]byte(text))
	if err != nil {
		t.Fatal(err)
	}

	return read
}

func patch(steps string) string {
	return `{"schemas":["urn:ietf:params:scim:api:messages:2.0:PatchOp"],"Operations":[` + steps + `]}`
}

func kind(err error) string {
	if refused, ok := errors.AsType[*Error](err); ok {
		return refused.Type
	}

	return ""
}

func TestPatchingAUser(t *testing.T) {
	id := "e-1"
	ana := User{Email: "ana@acme.test", Name: "Ana Maria Souza", ExternalID: &id, Active: true}
	for name, tt := range map[string]struct {
		steps string
		want  func(*User)
	}{
		"path":                     {`{"op":"replace","path":"active","value":false}`, func(u *User) { u.Active = false }},
		"no path":                  {`{"op":"Replace","value":{"active":false}}`, func(u *User) { u.Active = false }},
		"text for a boolean":       {`{"op":"Replace","path":"active","value":"False"}`, func(u *User) { u.Active = false }},
		"names in any case":        {`{"OP":"replace","Path":"ACTIVE","VALUE":false}`, func(u *User) { u.Active = false }},
		"schema before the path":   {`{"op":"replace","path":"urn:ietf:params:scim:schemas:core:2.0:User:active","value":false}`, func(u *User) { u.Active = false }},
		"work email of Entra":      {`{"op":"replace","path":"emails[type eq \"work\"].value","value":"A.S@acme.test"}`, func(u *User) { u.Email = "a.s@acme.test" }},
		"another email":            {`{"op":"replace","path":"emails[type eq \"home\"].value","value":"x@home.test"}`, func(*User) {}},
		"a list of emails":         {`{"op":"replace","value":{"emails":[{"value":"b@acme.test"},{"value":"c@acme.test","primary":true}]}}`, func(u *User) { u.Email = "c@acme.test" }},
		"one email, not primary":   {`{"op":"replace","path":"emails","value":[{"value":"b@acme.test"}]}`, func(u *User) { u.Email = "b@acme.test" }},
		"both parts of the name":   {`{"op":"replace","path":"name.givenName","value":"Ana Paula"},{"op":"replace","path":"name.familyName","value":"Lima"}`, func(u *User) { u.Name = "Ana Paula Lima" }},
		"half of the name":         {`{"op":"replace","path":"name","value":{"familyName":"Lima"}}`, func(u *User) { u.Name = "Ana Lima" }},
		"no external id":           {`{"op":"remove","path":"externalId"}`, func(u *User) { u.ExternalID = nil }},
		"a field nobody stores":    {`{"op":"add","path":"addresses[type eq \"work\"].locality","value":"Porto"}`, func(*User) {}},
		"the enterprise extension": {`{"op":"add","path":"urn:ietf:params:scim:schemas:extension:enterprise:2.0:User:department","value":"BI"}`, func(*User) {}},
		"an extension as a value":  {`{"op":"add","value":{"urn:ietf:params:scim:schemas:extension:enterprise:2.0:User":{"department":"BI"}}}`, func(*User) {}},
	} {
		t.Run(name, func(t *testing.T) {
			got, want := ana, ana
			tt.want(&want)
			if err := got.Patch(object(t, patch(tt.steps))); err != nil {
				t.Fatal(err)
			}
			if got.Email != want.Email || got.Name != want.Name || got.Active != want.Active || (got.ExternalID == nil) != (want.ExternalID == nil) {
				t.Errorf("got %+v, want %+v", got, want)
			}
		})
	}

	for name, tt := range map[string]struct{ steps, kind string }{
		"a role":                  {`{"op":"replace","path":"roles","value":[{"value":"owner"}]}`, "mutability"},
		"one role of many":        {`{"op":"add","path":"roles[primary eq true].value","value":"admin"}`, "invalidSyntax"},
		"a role without path":     {`{"op":"add","value":{"roles":["admin"]}}`, "mutability"},
		"a group":                 {`{"op":"add","path":"groups","value":[{"value":"x"}]}`, "mutability"},
		"a password":              {`{"op":"replace","path":"password","value":"x"}`, "invalidSyntax"},
		"not a boolean":           {`{"op":"replace","path":"active","value":"maybe"}`, "invalidValue"},
		"active removed":          {`{"op":"remove","path":"active"}`, "invalidValue"},
		"active as null":          {`{"op":"replace","path":"active","value":null}`, "invalidValue"},
		"no name":                 {`{"op":"replace","path":"displayName","value":" "}`, "invalidValue"},
		"a name that is a list":   {`{"op":"replace","path":"displayName","value":["x"]}`, "invalidValue"},
		"a name too long":         {`{"op":"replace","path":"displayName","value":"` + strings.Repeat("é", 256) + `"}`, "invalidValue"},
		"a byte no database has":  {`{"op":"replace","path":"displayName","value":"a\u0000b"}`, "invalidValue"},
		"not an email":            {`{"op":"replace","path":"userName","value":"ana"}`, "invalidValue"},
		"another verb":            {`{"op":"move","path":"active","value":true}`, "invalidSyntax"},
		"a path with two filters": {`{"op":"remove","path":"members[value eq \"a\" or value eq \"b\"]"}`, "invalidSyntax"},
		"a path that is a number": {`{"op":"replace","path":1,"value":true}`, "invalidSyntax"},
		"no value":                {`{"op":"replace"}`, "invalidSyntax"},
	} {
		t.Run(name, func(t *testing.T) {
			user := ana
			if err := user.Patch(object(t, patch(tt.steps))); kind(err) != tt.kind {
				t.Errorf("got %v", err)
			}
		})
	}
}

func TestReplacingAUser(t *testing.T) {
	gone := User{Email: "ana@acme.test", Name: "Ana", Active: false}
	if err := gone.Replace(object(t, `{"userName":"ANA@acme.test","displayName":"Ana S."}`)); err != nil {
		t.Fatal(err)
	}
	if gone.Active || gone.Name != "Ana S." || gone.Email != "ana@acme.test" {
		t.Errorf("a profile without active gave %+v", gone)
	}

	var user User
	for body, want := range map[string]string{
		`{"userName":"a@x.test"}`:                                                                     "a@x.test",
		`{"userName":"a@x.test","emails":[{"value":"b@x.test"}]}`:                                     "a@x.test",
		`{"userName":"a@x.test","emails":[{"value":"b@x.test"},{"value":"c@x.test","primary":true}]}`: "c@x.test",
		`{"userName":"ana","emails":[{"value":"b@x.test"}]}`:                                          "b@x.test",
	} {
		if err := user.Replace(object(t, body)); err != nil || user.Email != want {
			t.Errorf("%s gave %s, %v", body, user.Email, err)
		}
	}
	for _, body := range []string{`{"userName":"ana"}`, `{"userName":"a@x.test","active":"yes"}`, `{"userName":"a@x.test","name":"Ana"}`, `{"userName":"a@x.test","externalId":12}`} {
		if err := user.Replace(object(t, body)); kind(err) != "invalidValue" {
			t.Errorf("%s gave %v", body, err)
		}
	}
}

func TestPatchingAGroup(t *testing.T) {
	for name, tt := range map[string]struct{ steps, want string }{
		"add":                     {`{"op":"add","path":"members","value":[{"value":"C"},{"value":"a"}]}`, "a b c"},
		"add one, not in a list":  {`{"op":"add","path":"members","value":{"value":"c"}}`, "a b c"},
		"replace":                 {`{"op":"replace","path":"members","value":[{"value":"c"}]}`, "c"},
		"remove by path":          {`{"op":"remove","path":"members[value eq \"a\"]"}`, "b"},
		"remove by value":         {`{"op":"remove","path":"members","value":[{"value":"a"}]}`, "b"},
		"remove everybody":        {`{"op":"remove","path":"members"}`, ""},
		"remove nobody":           {`{"op":"remove","path":"members","value":[]}`, "a b"},
		"remove who is not there": {`{"op":"remove","path":"members[value eq \"z\"]"}`, "a b"},
		"the id Okta sends along": {`{"op":"replace","value":{"id":"g","displayName":"BI"}}`, "a b"},
	} {
		t.Run(name, func(t *testing.T) {
			group := Group{Name: "BI", Members: []string{"a", "b"}}
			if err := group.Patch(object(t, patch(tt.steps))); err != nil {
				t.Fatal(err)
			}
			if got := strings.Join(group.Members, " "); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
	for name, steps := range map[string]string{
		"no name":                 `{"op":"remove","path":"displayName"}`,
		"a member without id":     `{"op":"add","path":"members","value":[{"display":"Ana"}]}`,
		"replace inside a filter": `{"op":"replace","path":"members[value eq \"a\"]","value":[]}`,
		"a filter on the name":    `{"op":"remove","path":"members[display eq \"a\"]"}`,
	} {
		group := Group{Name: "BI", Members: []string{"a", "b"}}
		if err := group.Patch(object(t, patch(steps))); kind(err) == "" {
			t.Errorf("%s was accepted: %+v", name, group)
		}
	}
}

func TestBodiesThatAreNotOneObject(t *testing.T) {
	for _, body := range []string{``, `{}`, `[]`, `[{"userName":"a@x.test"}]`, `"x"`, `{"active":true,"active":false}`, `{"active":true,"Active":false}`, `{"a":{"b":1,"B":2}}`, `{"a":1}{"b":2}`} {
		if _, err := ReadObject([]byte(body)); kind(err) != "invalidSyntax" {
			t.Errorf("%s gave %v", body, err)
		}
	}
	for _, body := range []string{`{"Operations":[{"op":"replace","path":"active","value":false}]}`, patch(``), patch(`1`)} {
		if err := (&User{}).Patch(object(t, body)); kind(err) != "invalidSyntax" {
			t.Errorf("%s gave %v", body, err)
		}
	}
}

func TestFilters(t *testing.T) {
	for raw, want := range map[string]Filter{
		`userName eq "Ana@x.test"`:   {"username", "eq", "Ana@x.test"},
		` USERNAME Eq "a" `:          {"username", "eq", "a"},
		`userName co "\u00e9\"\\"`:   {"username", "co", `é"\`},
		`active eq False`:            {"active", "eq", "false"},
		`userName pr`:                {"username", "pr", ""},
		`urn:x:2.0:User:userName pr`: {"username", "pr", ""},
	} {
		if got, err := ReadFilter(raw, "username", "active"); err != nil || *got != want {
			t.Errorf("%s gave %+v, %v", raw, got, err)
		}
	}
	for _, raw := range []string{
		`userName eq "a" and active eq true`, `not (userName eq "a")`, `userName gt "a"`, `userName eq a`, `userName eq "a" x`,
		`password eq "a"`, `users.email eq "a"`, `userName eq "\x"`, `userName eq "\u0000"`, `userName`, `userName eq "a"" "`,
	} {
		if got, err := ReadFilter(raw, "username", "active"); kind(err) != "invalidFilter" {
			t.Errorf("%s gave %+v, %v", raw, got, err)
		}
	}
	for raw, want := range map[string]string{`active eq true`: "true", `active ne true`: "false", `active eq "false"`: "false", `active pr`: "", `active co "t"`: "", `active eq "x"`: ""} {
		filter, err := ReadFilter(raw, "active")
		if err != nil {
			t.Fatal(err)
		}
		active, err := filter.Active()
		if got := map[bool]string{true: "true", false: "false"}[active]; err == nil && got != want || (err != nil) != (want == "") {
			t.Errorf("%s gave %v, %v", raw, active, err)
		}
	}
}

func TestPages(t *testing.T) {
	for raw, want := range map[string]Page{
		"": {1, 100}, "startIndex=0&count=-1": {1, 0}, "startIndex=5&count=0": {5, 0}, "count=9999": {1, 200},
		"startIndex=x&count=y": {1, 100}, "startIndex=99999999999999": {1, 100},
	} {
		query, _ := url.ParseQuery(raw)
		if got := ReadPage(query, 100); got != want {
			t.Errorf("%s gave %+v", raw, got)
		}
	}
}
