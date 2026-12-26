package feature_test

import (
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"go.laravel.com/laraveltest"

	"app/models"
	"app/services"
	"app/tests"
)

// world answers for the sources of the live cards.
type world struct {
	lock   sync.Mutex
	status int
	asked  []*http.Request
}

func openWorld(client *laraveltest.Client) *world {
	w := &world{status: http.StatusOK}
	services.From(client.Context()).LiveData = &http.Client{Transport: carrier(func(r *http.Request) (*http.Response, error) {
		w.lock.Lock()
		defer w.lock.Unlock()
		w.asked = append(w.asked, r)
		body := `[{"data":"12/01/2027","valor":"5.10"},{"data":"13/01/2027","valor":"5.20"}]`
		if r.URL.Host == "api.met.no" {
			body = `{"properties":{"timeseries":[{"time":"2027-01-13T10:00:00Z","data":{"instant":{"details":{"air_temperature":21,"wind_speed":2}}}}]}}`
		}

		return &http.Response{StatusCode: w.status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	})}

	return w
}

func (w *world) expect(t *testing.T, count int) {
	t.Helper()
	w.lock.Lock()
	defer w.lock.Unlock()
	if len(w.asked) != count {
		t.Errorf("the sources were asked %d times, and not %d", len(w.asked), count)
	}
}

func TestLiveNumbersAreAskedOnceForEverybody(t *testing.T) {
	client := tests.New(t, map[string]string{"MD_STUDIO_URL": "https://bi.example.com"})
	client.TravelTo(time.Date(2027, 1, 13, 12, 30, 0, 0, time.UTC))
	w := openWorld(client)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	leo := tests.Join(t, client, "leo@example.com", models.Viewer, &ana.Organization)
	bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	const dollar = "/api/v1/live?quotes=usd&locale=pt-BR"
	body := client.WithToken(ana.Token).Get(dollar).AssertOK().Body
	for _, want := range []string{`"value":"5.2"`, "Dólar (venda)", "13/01/2027 · Banco Central do Brasil", `"license":"ODbL"`, `"checkedAt":"2027-01-13T12:30:00Z"`} {
		contains(t, body, want)
	}
	client.WithToken(leo.Token).Get(dollar).AssertOK()
	client.WithToken(bia.Token).Get("/api/v1/live?quotes=usd&locale=en").AssertOK()
	w.expect(t, 1)

	// The source stops: the last number stays, and it is left alone for a while.
	client.Travel(2 * time.Hour)
	w.status = http.StatusServiceUnavailable
	contains(t, client.WithToken(ana.Token).Get(dollar).AssertOK().Body, `"checkedAt":"2027-01-13T12:30:00Z"`)
	client.WithToken(ana.Token).Get(dollar).AssertOK()
	w.expect(t, 2)
	refused(t, client.WithToken(ana.Token).Get("/api/v1/live?quotes=eur"), http.StatusBadGateway, "live.unavailable")

	w.status = http.StatusOK
	contains(t, client.WithToken(ana.Token).Get("/api/v1/live?city=4305108").AssertOK().Body, "MET Norway")
	last := w.asked[len(w.asked)-1]
	if got := last.URL.RawQuery; got != "lat=-29.10&lon=-51.02" {
		t.Error(got)
	}
	if got := last.Header.Get("User-Agent"); !strings.HasSuffix(got, " https://bi.example.com") {
		t.Error(got)
	}
	for _, wrong := range []string{"", "?quotes=doge", "?city=1", "?quotes=usd&city=4305108"} {
		client.WithToken(ana.Token).Get("/api/v1/live" + wrong).AssertStatus(http.StatusUnprocessableEntity)
	}
	client.Get(dollar).AssertUnauthorized()
}

func TestAVisitorOnlySeesTheLiveCardsOfTheDashboard(t *testing.T) {
	client := tests.New(t, nil)
	client.TravelTo(time.Date(2027, 1, 13, 12, 30, 0, 0, time.UTC))
	openWorld(client)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	owner := client.WithToken(ana.Token)
	board, card, _ := twoCards(t, client, ana)
	layout := showing(card)
	layout["items"] = append(layout["items"].([]any),
		map[string]any{"kind": "text", "id": "money", "variant": "live", "live": map[string]any{"quotes": []string{"usd"}}, "x": 0, "y": 20, "w": 4, "h": 3},
		map[string]any{"kind": "text", "id": "note", "text": "x", "x": 0, "y": 30, "w": 4, "h": 3})
	address := dashboards + "/" + board
	owner.PatchJSON(address, map[string]any{"layout": layout}).AssertOK()
	link := public + linked(t, owner.PostJSON(address+"/public-link", nil)).Token
	client.Get(link + "/live/money").AssertStatus(http.StatusNotFound) // it is not published
	owner.PostJSON(address+"/publish", nil).AssertOK()
	token, _ := issued(t, client, ana, board, nil)
	contains(t, client.Get(link+"/live/money?locale=es").AssertOK().Body, "Dólar (venta)")
	client.Get(link + "/live/note").AssertNotFound()
	client.Get(link + "/live/other").AssertNotFound()
	contains(t, client.WithToken(token).Get(embed+"/dashboards/"+board+"/live/money").AssertOK().Body, `"value":"5.2"`)
}

func TestAnInstallationMayBringNothingFromOutside(t *testing.T) {
	client := tests.New(t, map[string]string{"MD_LIVE_DATA": "false"})
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	refused(t, client.WithToken(ana.Token).Get("/api/v1/live?quotes=usd"), http.StatusNotFound, "live.off")
}
