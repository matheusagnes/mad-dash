package whatsapp_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"app/engine/whatsapp"
)

var account = whatsapp.Account{Number: "106540352242922", Business: "102290129340398", Token: "a-token"}

func server(t *testing.T, answer func(r *http.Request, body string) (int, string)) *whatsapp.Client {
	t.Helper()
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer a-token" {
			t.Errorf("%s came without the token", r.URL.Path)
		}
		body, _ := io.ReadAll(r.Body)
		status, text := answer(r, string(body))
		w.WriteHeader(status)
		_, _ = io.WriteString(w, text)
	}))
	t.Cleanup(fake.Close)

	return &whatsapp.Client{HTTP: fake.Client(), Base: fake.URL}
}

const templates = `{"data":[
	{"name":"report","parameter_format":"NAMED","language":"pt_BR","status":"APPROVED","category":"UTILITY","components":[
		{"type":"BODY","text":"{{title}} em {{date}}: {{numbers}}, de {{title}}"},{"type":"FOOTER","text":"Responda SAIR para não receber mais"}]},
	{"name":"numbered","parameter_format":"POSITIONAL","language":"en","status":"APPROVED","category":"MARKETING","components":[
		{"type":"HEADER","format":"TEXT","text":"News"},{"type":"BODY","text":"{{2}} of {{1}}"},{"type":"BUTTONS","buttons":[{"type":"QUICK_REPLY","text":"Stop"}]}]},
	{"name":"silent","language":"en","status":"APPROVED","category":"UTILITY","components":[{"type":"BODY","text":"Hello"}]},
	{"name":"paused","language":"en","status":"PAUSED","category":"UTILITY","components":[{"type":"BODY","text":"Hello, stop"}]},
	{"name":"photo","language":"en","status":"APPROVED","category":"UTILITY","components":[{"type":"HEADER","format":"IMAGE"},{"type":"BODY","text":"Reply STOP"}]},
	{"name":"code","language":"en","status":"APPROVED","category":"AUTHENTICATION","components":[{"type":"BODY","text":"{{1}} stop"}]}
	],"paging":{"cursors":{"after":"next"},"next":"https://graph.facebook.com/next"}}`

func TestTheTemplatesOfAnAccount(t *testing.T) {
	client := server(t, func(r *http.Request, _ string) (int, string) {
		if r.URL.Path != "/102290129340398/message_templates" {
			t.Errorf("asked for %s", r.URL.Path)
		}
		if r.URL.Query().Get("after") == "next" {
			return 200, `{"data":[{"name":"last","language":"en","status":"APPROVED","category":"UTILITY","components":[{"type":"BODY","text":"Send stop"}]}],"paging":{"cursors":{"after":"end"}}}`
		}

		return 200, templates
	})
	found, err := client.Templates(t.Context(), account)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]whatsapp.Problem{
		"report": "", "numbered": "", "silent": whatsapp.NoWayOut, "paused": whatsapp.NotApproved, "photo": whatsapp.HasMedia, "code": whatsapp.OtherUse, "last": "",
	}
	if len(found) != len(want) {
		t.Fatalf("there are %d templates", len(found))
	}
	for _, one := range found {
		if one.Problem != want[one.Name] {
			t.Errorf("%s: %q", one.Name, one.Problem)
		}
	}
	if !slices.Equal(found[0].Variables, []string{"title", "date", "numbers"}) || !found[0].Named || !slices.Equal(found[1].Variables, []string{"1", "2"}) {
		t.Errorf("the variables are %v and %v", found[0].Variables, found[1].Variables)
	}
}

func TestSendingATemplate(t *testing.T) {
	sent := ""
	client := server(t, func(r *http.Request, body string) (int, string) {
		if r.Method == http.MethodGet {
			return 200, templates
		}
		if r.URL.Path != "/106540352242922/messages" {
			t.Errorf("sent to %s", r.URL.Path)
		}
		sent = body

		return 200, `{"messaging_product":"whatsapp","contacts":[{"input":"+5511987654321","wa_id":"551187654321","user_id":"BR.1"}],"messages":[{"id":"wamid.1"}]}`
	})
	template, err := client.Find(t.Context(), account, "report", "pt_BR")
	if err != nil {
		t.Fatal(err)
	}
	got, err := client.Send(t.Context(), account, "+5511987654321", template, []string{"Sales\n\tof today", "", strings.Repeat("a", 2000)})
	if err != nil || got != (whatsapp.Sent{ID: "wamid.1", User: "BR.1", Phone: "551187654321"}) {
		t.Fatalf("%+v, %v", got, err)
	}
	for _, part := range []string{`"messaging_product":"whatsapp"`, `"type":"template"`, `"to":"+5511987654321"`, `"code":"pt_BR"`,
		`{"parameter_name":"title","text":"Sales of today","type":"text"}`, `"text":"—"`, `aaa…"`} {
		if !strings.Contains(sent, part) {
			t.Errorf("there is no %s in %s", part, sent)
		}
	}
	if _, err := client.Send(t.Context(), account, "+5511987654321", template, []string{"one"}); !whatsapp.Is(err, whatsapp.Template) {
		t.Errorf("a template went without its values: %v", err)
	}
	if _, err := client.Find(t.Context(), account, "report", "en"); !whatsapp.Is(err, whatsapp.Template) {
		t.Errorf("found it in another language: %v", err)
	}
}

func TestWhatTheServiceRefuses(t *testing.T) {
	for name, test := range map[string]struct {
		status int
		body   string
		want   whatsapp.Kind
	}{
		"token":     {401, `{"error":{"code":190,"message":"secret words"}}`, whatsapp.Access},
		"payment":   {400, `{"error":{"code":131042}}`, whatsapp.Access},
		"rate":      {429, `{"error":{"code":130429}}`, whatsapp.Later},
		"broken":    {503, `<html>`, whatsapp.Later},
		"stopped":   {400, `{"error":{"code":131050}}`, whatsapp.Stopped},
		"nobody":    {400, `{"error":{"code":131026}}`, whatsapp.Recipient},
		"paused":    {400, `{"error":{"code":132015}}`, whatsapp.Template},
		"new error": {400, `{"error":{"code":999999}}`, whatsapp.Refused},
		"no id":     {200, `{"messages":[]}`, whatsapp.Unsure},
		"not JSON":  {200, `ok`, whatsapp.Unsure},
	} {
		t.Run(name, func(t *testing.T) {
			client := server(t, func(*http.Request, string) (int, string) { return test.status, test.body })
			_, err := client.Send(t.Context(), account, "+1", &whatsapp.Approved{Name: "a"}, nil)
			if !whatsapp.Is(err, test.want) || strings.Contains(err.Error(), "secret") {
				t.Errorf("got %v", err)
			}
		})
	}
	closed := httptest.NewServer(nil)
	closed.Close()
	client := &whatsapp.Client{HTTP: http.DefaultClient, Base: closed.URL}
	if _, err := client.Send(t.Context(), account, "+1", &whatsapp.Approved{Name: "a"}, nil); !whatsapp.Is(err, whatsapp.Later) || strings.Contains(err.Error(), "127.0.0.1") {
		t.Errorf("nobody there: %v", err)
	}
}

func TestStopping(t *testing.T) {
	for text, want := range map[string]bool{
		"SAIR": true, "sair.": true, "Parar!": true, "Quero sair da lista, por favor": true, "STOP": true, "please stop": true, "Cancelar": true, "arrêt": true, "Unsubscribe": true, "opt-out": true, "baja": true,
		"": false, "obrigado": false, "vai cancelar o pedido?": false, "sairei cedo": false, "por favor": false, "end of month?": false,
	} {
		if whatsapp.Stops(text) != want {
			t.Errorf("%q stops: %t", text, !want)
		}
	}
	if !whatsapp.Returns("Voltar") || !whatsapp.Returns("start") || whatsapp.Returns("sair") {
		t.Error("coming back is not understood")
	}
}

func TestReadingWhatTheServiceTells(t *testing.T) {
	body := []byte(`{"object":"whatsapp_business_account","entry":[{"id":"1","changes":[{"field":"messages","value":{"metadata":{"phone_number_id":"106540352242922"},
		"messages":[{"from":"551187654321","from_user_id":"BR.1","id":"a","timestamp":"1750091045","type":"text","text":{"body":"Sair"}},
			{"from_user_id":"BR.2","id":"b","timestamp":"1750091046","type":"button","context":{"id":"wamid.9"},"button":{"payload":"Stop","text":"Stop"}},
			{"from":"1","id":"c","timestamp":"1750091047","type":"image","image":{"id":"5"}}]}},
		{"field":"messages","value":{"metadata":{"phone_number_id":"106540352242922"},"statuses":[{"id":"wamid.1","status":"failed","timestamp":"1750091048","recipient_id":"551187654321","errors":[{"code":131050}]}]}},
		{"field":"user_preferences","value":{"metadata":{"phone_number_id":"106540352242922"},"user_preferences":[{"wa_id":"16505551234","user_id":"US.1","category":"marketing_messages","value":"resume","timestamp":1731705721}]}},
		{"field":"something_new","value":{"a":[1]}}]}]}`)
	news, err := whatsapp.Read(body)
	if err != nil || len(news) != 4 {
		t.Fatalf("%+v, %v", news, err)
	}
	if !news[0].Stop || news[0].Person != (whatsapp.Person{Phone: "551187654321", User: "BR.1"}) || news[0].At.Unix() != 1750091045 {
		t.Errorf("a text: %+v", news[0])
	}
	if !news[1].Stop || news[1].Person.Phone != "" || news[1].Person.User != "BR.2" || news[1].Message != "wamid.9" {
		t.Errorf("a button: %+v", news[1])
	}
	if !news[2].Stop || news[2].Status != "failed" || news[2].Code != 131050 {
		t.Errorf("a failure: %+v", news[2])
	}
	if !news[3].Return || news[3].At.Unix() != 1731705721 {
		t.Errorf("a preference: %+v", news[3])
	}
	if _, err := whatsapp.Read([]byte("no")); err == nil {
		t.Error("read what is not JSON")
	}
}

func TestTheSignature(t *testing.T) {
	mac := hmac.New(sha256.New, []byte("secret"))
	mac.Write([]byte("body"))
	good := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	if !whatsapp.Signed("secret", good, []byte("body")) {
		t.Error("the right one was refused")
	}
	for _, wrong := range [][3]string{{"secret", good, "other"}, {"other", good, "body"}, {"secret", "", "body"}, {"", good, "body"}, {"secret", "sha256=zz", "body"}} {
		if whatsapp.Signed(wrong[0], wrong[1], []byte(wrong[2])) {
			t.Errorf("%q was accepted", wrong)
		}
	}
}

func TestTheSameNumberWrittenInTwoWays(t *testing.T) {
	for a, b := range map[string]string{"+5511987654321": "551187654321", "+54 9 11 2345-6789": "541123456789", "+52 1 55 1234 5678": "525512345678", "+1 650 555 1234": "16505551234"} {
		if whatsapp.Same(a) != whatsapp.Same(b) {
			t.Errorf("%s is not %s", a, b)
		}
	}
	if whatsapp.Same("+5511987654321") == whatsapp.Same("+5511987654322") {
		t.Error("two people are the same")
	}
}
