package feature_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json/v2"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/mail"
	"go.laravel.com/mailtest"
	"go.laravel.com/model"
	"go.laravel.com/webtest"

	"app/mails"
	"app/models"
	"app/tenant"
	"app/tests"
)

const (
	current = "/api/v1/organizations/current"
	drawing = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 80 20" onload="alert(1)"><script>alert(2)</script><path d="M0 0h80v20z" fill="#c2410c"/></svg>`
)

func photo(t *testing.T, shade uint8) []byte {
	t.Helper()
	drawn := image.NewRGBA(image.Rect(0, 0, 40, 20))
	for x := range 40 {
		for y := range 20 {
			drawn.Set(x, y, color.RGBA{shade, 0, 0, 255})
		}
	}
	var file bytes.Buffer
	if err := png.Encode(&file, drawn); err != nil {
		t.Fatal(err)
	}

	return file.Bytes()
}

func stored(t *testing.T, response *webtest.Response) string {
	t.Helper()

	return ulidOf(t, response.AssertStatus(http.StatusCreated).Body)
}

func asFile(name string, content []byte) webtest.File {
	return webtest.File{Field: "file", Name: name, Content: content}
}

func TestABrandIsSeenBeforeAnybodySignsIn(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Admin, nil)
	admin := client.WithToken(ana.Token)
	if body := client.Get("/api/v1/auth/sso-config").AssertOK().Body; strings.Contains(body, `"brand"`) {
		t.Errorf("nobody chose a brand: %s", body)
	}

	sent := admin.Upload(current+"/brand/files", url.Values{"kind": {"picture"}}, asFile("logo.png", []byte(drawing))).AssertStatus(http.StatusCreated)
	contains(t, sent.Body, `"type":"image/svg+xml"`) // whatever its name says
	logo := stored(t, sent)
	body := admin.PutJSON(current+"/brand", map[string]any{"name": "Acme Insights", "accent": "#c2410c", "logo": logo}).AssertOK().Body
	contains(t, body, `"mailLogo":false`) // no SVG in an email
	contains(t, body, `"doorstep":true`)
	config := client.Get("/api/v1/auth/sso-config").AssertOK().Body
	contains(t, config, `"brand":{"name":"Acme Insights"`)
	contains(t, config, `"/api/public/v1/brand/`+logo+`"`)
	contains(t, admin.Get(current).AssertOK().Body, `"brand":{"name":"Acme Insights"`)

	file := client.Get("/api/public/v1/brand/" + logo).AssertOK()
	for _, bad := range []string{"script", "onload", "alert"} {
		if strings.Contains(file.Body, bad) {
			t.Errorf("the logo still has %q: %s", bad, file.Body)
		}
	}
	for name, want := range map[string]string{"Content-Type": "image/svg+xml", "X-Content-Type-Options": "nosniff", "Content-Security-Policy": "default-src 'none'; style-src 'unsafe-inline'; sandbox"} {
		if got := file.Header.Get(name); got != want {
			t.Errorf("%s is %q, want %q", name, got, want)
		}
	}

	// Only what was sent changes, and null goes back to the product.
	contains(t, admin.PutJSON(current+"/brand", map[string]any{"accent": nil}).AssertOK().Body, `"name":"Acme Insights","accent":""`)
	admin.PutJSON(current+"/brand", map[string]any{"logo": nil, "name": ""}).AssertOK()
	client.Get("/api/public/v1/brand/" + logo).AssertNotFound()
	if body := client.Get("/api/v1/auth/sso-config").AssertOK().Body; strings.Contains(body, `"brand"`) {
		t.Errorf("the brand is still there: %s", body)
	}
}

func TestThePageToSignInTellsOfNobodyAmongMany(t *testing.T) {
	for setting, want := range map[string]bool{"": false, "bia": true} {
		values := map[string]string{}
		if setting != "" {
			values["MD_BRAND_ORGANIZATION"] = setting
		}
		client := tests.New(t, values)
		ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
		bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
		if err := model.Update(client.Context(), &bia.Organization, map[string]any{"slug": "bia"}); err != nil {
			t.Fatal(err)
		}
		client.WithToken(ana.Token).PutJSON(current+"/brand", map[string]any{"name": "Secret customer"}).AssertOK()
		client.WithToken(bia.Token).PutJSON(current+"/brand", map[string]any{"name": "Host"}).AssertOK()
		body := client.Get("/api/v1/auth/sso-config").AssertOK().Body
		if strings.Contains(body, "Secret customer") || strings.Contains(body, "Host") != want {
			t.Errorf("with %q: %s", setting, body)
		}
	}
}

func TestWhoMayChangeHowThingsLook(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Admin, nil)
	eva := tests.Join(t, client, "eva@example.com", models.Editor, &ana.Organization)
	leo := tests.Join(t, client, "leo@example.com", models.Viewer, &ana.Organization)
	bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	admin := client.WithToken(ana.Token)
	theme := ulidOf(t, admin.PostJSON(current+"/themes", themed("Night", nil)).AssertStatus(http.StatusCreated).Body)
	logo := stored(t, admin.Upload(current+"/brand/files", url.Values{"kind": {"picture"}}, asFile("a.png", photo(t, 9))))
	picture := asFile("a.png", photo(t, 1))
	kind := url.Values{"kind": {"picture"}}

	for name, as := range map[string]*laraveltest.Client{"a reader": client.WithToken(leo.Token), "an editor": client.WithToken(eva.Token)} {
		for what, answer := range map[string]*webtest.Response{
			"the brand": as.Get(current + "/brand"), "changing it": as.PutJSON(current+"/brand", map[string]any{"name": "x"}),
			"a file": as.Upload(current+"/brand/files", kind, picture), "a theme": as.PostJSON(current+"/themes", themed("Mine", nil)),
			"another theme": as.PutJSON(current+"/themes/"+theme, themed("Mine", nil)), "no theme": as.Delete(current + "/themes/" + theme),
			"trying colors": as.PostJSON(current+"/themes/check", themed("", nil)),
		} {
			if answer.Status != http.StatusForbidden {
				t.Errorf("%s got %s: %d %s", name, what, answer.Status, answer.Body)
			}
		}
	}
	refused(t, client.WithToken(leo.Token).Upload(current+"/pictures", nil, picture), http.StatusForbidden, "auth.forbidden")
	refused(t, client.WithToken(leo.Token).Get(current+"/themes"), http.StatusForbidden, "auth.forbidden")
	contains(t, client.WithToken(eva.Token).Get(current+"/themes").AssertOK().Body, `"name":"Night"`)

	other := client.WithToken(bia.Token)
	contains(t, other.Get(current+"/themes").AssertOK().Body, `"data":[]`)
	other.PutJSON(current+"/themes/"+theme, themed("Theirs", nil)).AssertNotFound()
	other.Delete(current + "/themes/" + theme).AssertNotFound()
	for field, ulid := range map[string]string{"logo": logo, "theme": theme} {
		taken, none := other.PutJSON(current+"/brand", map[string]any{field: ulid}), other.PutJSON(current+"/brand", map[string]any{field: strings.Repeat("0", 26)})
		if taken.Status != http.StatusUnprocessableEntity || taken.Body != none.Body {
			t.Errorf("the %s of another organization is told apart: %s and %s", field, taken.Body, none.Body)
		}
	}
	// A picture is no font, and one of a card is not for everybody.
	refused(t, admin.PutJSON(current+"/brand", map[string]any{"font": logo}), http.StatusUnprocessableEntity, "validation.failed")
	inside := stored(t, admin.Upload(current+"/pictures", nil, picture))
	refused(t, admin.PutJSON(current+"/brand", map[string]any{"logo": inside}), http.StatusUnprocessableEntity, "validation.failed")
	client.Get("/api/public/v1/brand/" + inside).AssertNotFound()
}

func TestAFileIsWhatItHasInside(t *testing.T) {
	client := tests.New(t, map[string]string{"MD_PICTURE_MAX_KB": "20"})
	ana := tests.Join(t, client, "ana@example.com", models.Admin, nil)
	admin := client.WithToken(ana.Token)
	for name, content := range map[string][]byte{
		"page.png": []byte("<html><script>alert(1)</script></html>"), "logo.svg": []byte("%PDF-1.7"), "empty.png": nil,
		"large.svg": []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1 1"><!--` + strings.Repeat("x", 30<<10) + `--></svg>`),
	} {
		answer := admin.Upload(current+"/pictures", nil, asFile(name, content))
		if answer.Status != http.StatusUnprocessableEntity {
			t.Errorf("%s: got %d %s", name, answer.Status, answer.Body)
		}
	}
	refused(t, admin.Upload(current+"/brand/files", url.Values{"kind": {"font"}}, asFile("font.ttf", photo(t, 1))), http.StatusUnprocessableEntity, "validation.failed")
	refused(t, admin.PostJSON(current+"/pictures", map[string]any{"file": "text"}), http.StatusUnprocessableEntity, "validation.failed")
}

// themed is the body of a theme.
func themed(name string, light map[string]any) map[string]any {
	if light == nil {
		light = map[string]any{"accent": "#0f766e"}
	}
	body := map[string]any{"theme": map[string]any{"mode": "auto", "light": light, "radius": 4, "spacing": "compact", "palette": []string{"#0f766e"}}}
	if name != "" {
		body["name"] = name
	}

	return body
}

func TestAThemeThatNobodyCouldReadIsNotSaved(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Admin, nil)
	admin := client.WithToken(ana.Token)
	pale := map[string]any{"card": "#ffffff", "text": "#dddddd"}

	refused(t, admin.PostJSON(current+"/themes", themed("Pale", pale)), http.StatusUnprocessableEntity, "theme.unreadable")
	contains(t, admin.PostJSON(current+"/themes/check", themed("", pale)).AssertOK().Body, `"what":"text"`)
	contains(t, admin.PostJSON(current+"/themes/check", themed("", nil)).AssertOK().Body, `"problems":[]`)
	refused(t, admin.PutJSON(current+"/brand", map[string]any{"accent": "#fefefe"}), http.StatusUnprocessableEntity, "theme.unreadable")
	for _, wrong := range []map[string]any{
		{"accent": "red"}, {"accent": "#fff;}body{display:none"}, {"page": 7},
	} {
		refused(t, admin.PostJSON(current+"/themes", themed("Wrong", wrong)), http.StatusUnprocessableEntity, "validation.failed")
	}
	admin.PostJSON(current+"/themes", themed("Good", nil)).AssertStatus(http.StatusCreated)
	refused(t, admin.PostJSON(current+"/themes", themed("Good", nil)), http.StatusUnprocessableEntity, "validation.failed")
}

func accentOf(t *testing.T, body string) string {
	t.Helper()
	var answer struct {
		Data struct {
			Theme *string
			Look  *struct{ Light struct{ Accent string } }
		}
	}
	if err := json.Unmarshal([]byte(body), &answer, json.MatchCaseInsensitiveNames(true)); err != nil {
		t.Fatal(err)
	}
	if answer.Data.Look == nil {
		return ""
	}

	return answer.Data.Look.Light.Accent
}

func TestWhichThemeADashboardHas(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	board, _, _ := twoCards(t, client, ana)
	owner, address := client.WithToken(ana.Token), dashboards+"/"+board
	link := linked(t, owner.PostJSON(address+"/public-link", nil)).Token
	client.WithToken(bia.Token).PostJSON(current+"/themes", themed("Theirs", nil)).AssertStatus(http.StatusCreated)
	made := map[string]string{}
	for name, accent := range map[string]string{"Usual": "#1d4ed8", "Board": "#b91c1c", "Token": "#6d28d9"} {
		made[name] = ulidOf(t, owner.PostJSON(current+"/themes", themed(name, map[string]any{"accent": accent})).AssertStatus(http.StatusCreated).Body)
	}
	seen := func(theme any) [3]string {
		t.Helper()
		token, _ := issued(t, client, ana, board, map[string]any{"theme": theme})

		return [3]string{
			accentOf(t, owner.Get(address).AssertOK().Body), accentOf(t, client.Get(public+link).AssertOK().Body),
			accentOf(t, client.WithToken(token).Get(embed+"/dashboards/"+board).AssertOK().Body),
		}
	}
	expect := func(when string, theme any, want [3]string) {
		t.Helper()
		if got := seen(theme); got != want {
			t.Errorf("%s: got %v, want %v", when, got, want)
		}
	}

	expect("with nothing", nil, [3]string{})
	owner.PutJSON(current+"/brand", map[string]any{"accent": "#0e7490"}).AssertOK()
	expect("with a color", nil, [3]string{"#0e7490", "#0e7490", "#0e7490"})
	owner.PutJSON(current+"/brand", map[string]any{"theme": made["Usual"]}).AssertOK()
	expect("with the one of the organization", nil, [3]string{"#1d4ed8", "#1d4ed8", "#1d4ed8"})
	contains(t, owner.PatchJSON(address, map[string]any{"theme": "Board"}).AssertOK().Body, `"theme":"Board"`)
	expect("with its own", nil, [3]string{"#b91c1c", "#b91c1c", "#b91c1c"})
	expect("with the one of the token", "Token", [3]string{"#b91c1c", "#b91c1c", "#6d28d9"})
	expect("with one of another organization", "Theirs", [3]string{"#b91c1c", "#b91c1c", "#b91c1c"})
	owner.Delete(current + "/themes/" + made["Board"]).AssertNoContent()
	expect("without its own", nil, [3]string{"#1d4ed8", "#1d4ed8", "#1d4ed8"})
	contains(t, owner.PatchJSON(address, map[string]any{"theme": "Token"}).AssertOK().Body, `"theme":"Token"`)
	var refusals []string
	for _, name := range []string{"Theirs", "Tokne"} {
		answer := owner.PatchJSON(address, map[string]any{"theme": name})
		refused(t, answer, http.StatusUnprocessableEntity, "validation.failed")
		refusals = append(refusals, answer.Body)
	}
	if refusals[0] != refusals[1] {
		t.Errorf("a theme of another organization is told apart: %s", refusals)
	}
	contains(t, owner.Get(address).AssertOK().Body, `"theme":"Token"`)
	for _, none := range []any{"", nil} {
		owner.PatchJSON(address, map[string]any{"theme": "Token"}).AssertOK()
		if body := owner.PatchJSON(address, map[string]any{"theme": none}).AssertOK().Body; strings.Contains(body, `"theme":"`) {
			t.Errorf("%v did not take the theme away: %s", none, body)
		}
	}
}

func TestAPictureIsOfWhoSeesItsDashboard(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	eva := tests.Join(t, client, "eva@example.com", models.Editor, &ana.Organization)
	leo := tests.Join(t, client, "leo@example.com", models.Viewer, &ana.Organization)
	bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	owner := client.WithToken(ana.Token)
	board, card, _ := twoCards(t, client, ana)
	other := arranged(t, client, ana, "Of the directors", card)
	directors := strings.TrimPrefix(other, dashboards+"/")
	shown, secret := stored(t, owner.Upload(current+"/pictures", nil, asFile("a.png", photo(t, 1)))), stored(t, owner.Upload(current+"/pictures", nil, asFile("b.png", photo(t, 2))))
	with := func(picture, text string) map[string]any {
		layout := showing(card)
		layout["items"] = append(layout["items"].([]any), map[string]any{
			"kind": "text", "id": "p1", "variant": "image", "picture": picture, "text": text, "dashboard": directors, "x": 0, "y": 20, "w": 6, "h": 4,
		})

		return map[string]any{"layout": layout}
	}
	address := dashboards + "/" + board
	contains(t, owner.PatchJSON(address, with(shown, "The shop")).AssertOK().Body, `"picture":"`+shown+`"`)
	at := func(ulid string) string { return address + "/pictures/" + ulid }

	// It is only a draft.
	reader := client.WithToken(leo.Token)
	reader.Get(at(shown)).AssertNotFound()
	client.WithToken(eva.Token).Get(at(shown) + "?mode=draft").AssertOK()
	reader.Get(at(shown) + "?mode=draft").AssertNotFound()
	owner.PostJSON(address+"/publish", nil).AssertOK()
	link := linked(t, owner.PostJSON(address+"/public-link", nil)).Token
	single := linked(t, owner.PostJSON(address+"/public-link", map[string]any{"widget": card})).Token
	token, _ := issued(t, client, ana, board, nil)

	for name, there := range map[string]struct {
		client *laraveltest.Client
		at     string
	}{
		"a reader": {reader, address}, "a link": {client, public + link}, "a token": {client.WithToken(token), embed + "/dashboards/" + board},
	} {
		if got := there.client.Get(there.at + "/pictures/" + shown).AssertOK(); got.Header.Get("Content-Type") != "image/png" || !strings.HasPrefix(got.Header.Get("Cache-Control"), "private") {
			t.Errorf("%s: got %v", name, got.Header)
		}
		hidden, none := there.client.Get(there.at+"/pictures/"+secret), there.client.Get(there.at+"/pictures/"+strings.Repeat("0", 26))
		if hidden.Status != http.StatusNotFound || hidden.Body != none.Body {
			t.Errorf("%s: a picture that is not there is told apart: %d %s and %d %s", name, hidden.Status, hidden.Body, none.Status, none.Body)
		}
	}
	client.Get(public + single + "/pictures/" + shown).AssertNotFound()
	client.WithToken(bia.Token).Get(at(shown)).AssertNotFound()

	// It leads nowhere for who has no account, and nothing tells that it did.
	page := client.Get(public + link).AssertOK().Body
	contains(t, page, `"picture":"`+shown+`"`)
	if strings.Contains(page, directors) {
		t.Errorf("the page tells of another dashboard: %s", page)
	}

	// Who knows its ULID does not see it by putting it in a card of theirs.
	mine := arranged(t, client, eva, "Mine", card)
	editor := client.WithToken(eva.Token)
	for _, ulid := range []string{secret, strings.Repeat("0", 26)} {
		refused(t, editor.PatchJSON(mine, with(ulid, "")), http.StatusUnprocessableEntity, "validation.failed")
	}
	// The files of the brand are deleted with it, so they are not for cards.
	logo := stored(t, owner.Upload(current+"/brand/files", url.Values{"kind": {"picture"}}, asFile("logo.png", photo(t, 3))))
	refused(t, owner.PatchJSON(address, with(logo, "")), http.StatusUnprocessableEntity, "validation.failed")
	owner.Get(at(logo)).AssertNotFound()
	// The one that is already there may stay.
	editor.PatchJSON(address, with(shown, "Another text")).AssertOK()
}

func TestAPictureThatNoDashboardHasIsDeleted(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	owner := client.WithToken(ana.Token)
	send := func(shade uint8) string {
		return stored(t, owner.Upload(current+"/pictures", nil, asFile("a.png", photo(t, shade))))
	}
	with := func(picture string) map[string]any {
		return map[string]any{"layout": map[string]any{"tabs": []any{}, "items": []any{
			map[string]any{"kind": "text", "id": "p1", "variant": "image", "picture": picture, "text": "", "x": 0, "y": 0, "w": 6, "h": 4},
		}}}
	}
	published, draft, trashed := arranged(t, client, ana, "Published"), arranged(t, client, ana, "Draft"), arranged(t, client, ana, "Trashed")
	ancient, inDraft, inTrash, unused, sentAgain := send(1), send(2), send(3), send(4), send(5)
	logo := stored(t, owner.Upload(current+"/brand/files", url.Values{"kind": {"picture"}}, asFile("logo.png", photo(t, 6))))
	owner.PatchJSON(published, with(ancient)).AssertOK()
	owner.PostJSON(published+"/publish", nil).AssertOK()
	owner.PatchJSON(published, map[string]any{"layout": map[string]any{"tabs": []any{}, "items": []any{}}}).AssertOK()
	owner.PostJSON(published+"/publish", nil).AssertOK()
	owner.PatchJSON(draft, with(inDraft)).AssertOK()
	owner.PatchJSON(trashed, with(inTrash)).AssertOK()
	owner.Delete(trashed).AssertNoContent()

	left := func(want ...string) {
		t.Helper()
		client.Command("mad-dash:prune-pictures").AssertSuccessful()
		got, err := tenant.Unscoped[models.Attachment]("a test").Pluck[string](client.Context(), "ulid")
		if err != nil {
			t.Fatal(err)
		}
		slices.Sort(got)
		if slices.Sort(want); !slices.Equal(got, want) {
			t.Errorf("got %q, want %q", got, want)
		}
	}
	letterhead := func(name string) (ulid, address string) {
		t.Helper()
		body := map[string]any{"name": name, "logo": "data:image/png;base64," + base64.StdEncoding.EncodeToString(photo(t, uint8(len(name))))}
		address = letterheads + "/" + ulidOf(t, owner.PostJSON(letterheads, body).AssertStatus(http.StatusCreated).Body)
		found, err := tenant.Unscoped[models.Attachment]("a test").WhereEq("purpose", models.ForLetterhead).OrderByDesc("id").First(client.Context())
		if err != nil {
			t.Fatal(err)
		}

		return found.ULID, address
	}
	heading, thrown := letterhead("Kept, in the trash")
	owner.Delete(thrown).AssertNoContent()
	replaced, address := letterhead("Without its logo")
	owner.PatchJSON(address, map[string]any{"logo": nil}).AssertOK()

	client.Travel(23 * time.Hour)
	left(heading, replaced, ancient, inDraft, inTrash, unused, sentAgain, logo)
	if again := send(5); again != sentAgain {
		t.Errorf("the same picture has two addresses: %s and %s", sentAgain, again)
	}
	client.Travel(2 * time.Hour)
	left(heading, ancient, inDraft, inTrash, sentAgain, logo)
	client.Travel(25 * time.Hour)
	left(heading, ancient, inDraft, inTrash, logo)
}

func TestPicturesThatNobodyUsesMakeRoom(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	owner := client.WithToken(ana.Token)
	ctx := tenant.WithOrganization(client.Context(), &ana.Organization)
	err := db.Transaction(ctx, func(ctx context.Context) error {
		for range 1000 {
			if err := tenant.Create(ctx, &models.Attachment{Purpose: models.ForCard, Type: "image/png", Content: []byte("x")}); err != nil {
				return err
			}
		}

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	one := asFile("a.png", photo(t, 1))
	refused(t, owner.Upload(current+"/pictures", nil, one), http.StatusUnprocessableEntity, "validation.failed")
	client.Travel(25 * time.Hour)
	stored(t, owner.Upload(current+"/pictures", nil, one))
}

func TestABrandIsNotReadAgain(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	owner := client.WithToken(ana.Token)
	send := func(shade uint8) string {
		return "/api/public/v1/brand/" + stored(t, owner.Upload(current+"/brand/files", url.Values{"kind": {"picture"}}, asFile("a.png", photo(t, shade))))
	}
	one, other := send(1), send(2)
	tag := client.Get(one).AssertOK().Header.Get("ETag")
	again := client.WithHeader("If-None-Match", tag).Get(one)
	if again.Status != http.StatusNotModified || again.Body != "" || again.Header.Get("ETag") != tag || !strings.Contains(again.Header.Get("Cache-Control"), "immutable") {
		t.Errorf("got %d with %d bytes and %v", again.Status, len(again.Body), again.Header)
	}
	client.WithHeader("If-None-Match", tag).Get(other).AssertOK()
	gone := "/api/public/v1/brand/" + strings.Repeat("0", 26)
	client.WithHeader("If-None-Match", `"`+strings.Repeat("0", 26)+`"`).Get(gone).AssertNotFound()

	// The limit gives some back while the test asks.
	asked := 1
	for asked < 3000 && client.WithIP("203.0.113.9").Get(gone).Status != http.StatusTooManyRequests {
		asked++
	}
	if asked <= 600 || asked == 3000 {
		t.Errorf("one network was stopped after %d", asked)
	}
	client.WithIP("203.0.114.9").Get(one).AssertOK()
}

func TestAnEmailIsFromTheOrganization(t *testing.T) {
	client := tests.New(t, nil)
	emails := mailtest.New(client)
	ana := tests.Join(t, client, "ana@example.com", models.Admin, nil)
	admin := client.WithToken(ana.Token)
	logo := stored(t, admin.Upload(current+"/brand/files", url.Values{"kind": {"picture"}}, asFile("logo.png", photo(t, 200))))
	contains(t, admin.PutJSON(current+"/brand", map[string]any{"name": "Acme <Insights>", "accent": "#c2410c", "logo": logo}).AssertOK().Body, `"mailLogo":true`)
	for _, name := range []string{"Acme\r\nBcc: eve@evil.example", "Acme\nInsights", "Acme\u2028Insights", "Ac\x00me"} {
		refused(t, admin.PutJSON(current+"/brand", map[string]any{"name": name}), http.StatusUnprocessableEntity, "validation.failed")
	}
	admin.PostJSON(current+"/invitations", map[string]any{"email": "bia@example.com", "role": "editor"}).AssertStatus(http.StatusCreated)

	emails.AssertQueued(func(m mails.OrganizationInvitation, email mail.QueuedEmail) bool {
		return strings.HasSuffix(email.Subject, " on Acme <Insights>") && strings.Contains(email.HTML, "Acme &lt;Insights&gt;") &&
			strings.Contains(email.HTML, `src="cid:logo"`) && strings.Contains(email.HTML, "background:#c2410c") && !strings.Contains(email.HTML, "mad-dash")
	})
}
