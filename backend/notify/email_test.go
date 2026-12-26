package notify_test

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"strings"
	"testing"

	"go.laravel.com/lang"
	"go.laravel.com/laraveltest"
	"go.laravel.com/mailtest"

	"app/engine/insight"
	"app/engine/network"
	"app/engine/sheet"
	"app/models"
	"app/notify"
	"app/tenant"
	"app/tests"
)

// within is where messages are sent from: always from an organization, which chose how dates and
// numbers are written.
func within(client *laraveltest.Client) context.Context {
	return tenant.WithOrganization(client.Context(), &models.Organization{})
}

func emails(to ...string) notify.Channel {
	return notify.Channel{ULID: "01e", Type: notify.Email, Enabled: true, Config: notify.Config{Recipients: to}}
}

func TestEmailsAreInTheLanguageOfTheirReader(t *testing.T) {
	client := tests.New(t, nil)
	sent := mailtest.New(client)
	sender := notify.NewSender(&network.Guard{}, settings)
	table := notify.Table{Table: sheet.Table{Name: "Países <b>", Headers: []string{"País", "Total"}, Rows: [][]sheet.Cell{{{Value: "BR"}, {Value: 1234.5}}}}, Total: 1200}
	report := notify.Message{
		Kind: notify.Insights, Title: "Vendas\r\nBcc: x@x.com", URL: "https://bi.example.com/d/1", At: check.At, Limit: 5 << 20,
		Tables:   []notify.Table{table, {Table: sheet.Table{Name: "Quebrado"}, Failed: true}, {Table: sheet.Table{Name: "Vazio"}}},
		Files:    []sheet.File{{Name: "vendas.csv", Type: "text/csv", Content: []byte("x")}},
		TooLarge: []sheet.Skipped{{Name: "vendas.xlsx", Size: 6 << 20}}, Cut: []string{"Países"},
		Report: &notify.Report{
			Narrative: "Caiu <i>muito</i>",
			Findings: []insight.Finding{
				{Widget: "Diário", Metric: "vendas", Kind: insight.Gap, Missing: []string{"2026-07-20", "2026-07-21"}, MissingCount: 2},
				{Widget: "Diário", Metric: "vendas", Kind: insight.Crossed, Value: 1500, Baseline: new(1000.0), ComparedTo: "gt", Aggregation: insight.Sum},
				{Widget: "Diário", Metric: "vendas", Kind: insight.Unusual, At: "2026-07-21", Value: 5, Baseline: new(1000.0)},
				{Widget: "Diário", Metric: "vendas", Kind: insight.UnusualDay, At: "2026-07-21", Value: 5, Baseline: new(1000.0)},
			},
			Drills: []insight.Drill{{Widget: "Diário", Metric: "vendas", Dimension: "Região", Segments: []insight.Segment{
				{Label: "Sul", Current: new(5.0), Baseline: new(100.0), Delta: new(-95.0), Share: new(66.6667)},
				{Label: "Norte", Current: new(50.0)}, {Label: "Leste", Baseline: new(20.0)},
			}}},
		},
	}
	for _, c := range []struct {
		language, subject string
		message           notify.Message
		want              []string
	}{
		{"en", "mad-dash test notification", check, []string{"If you can read this", "Fri, Dec 25, 2026 6:57 PM UTC", `lang="en"`, `href="http://localhost:8000/settings"`}},
		{"pt_BR", "Notificação de teste do mad-dash", check, []string{"Se você está lendo isto", "25/12/2026 18:57 UTC", `lang="pt-BR"`}},
		{"es", "Notificación de prueba de mad-dash", check, []string{"Si puedes leer esto", `lang="es"`}},
		{"pt_BR", "Alerta: Sales <!channel> & co -31,5% < -20% (14/07/2026: 300 → 21/07/2026: 205,5)", alert(t), []string{
			"Sales &lt;!channel&gt; &amp; co chegou a -31,5%", "variação em relação ao período anterior", "R$\u00a01.234,50", "Mostrando 2 de 3 linhas.", "Abrir a análise",
		}},
		{"pt_BR", "Vendas Bcc: x@x.com — 4 mudanças encontradas.", report, []string{
			"Diário · vendas: 2 períodos sem dados, o último em 21/07/2026", "Diário · vendas: 1.500 &gt; 1.000 no momento deste resumo",
			"quando o habitual é 1.000", "para esse dia da semana é 1.000", "Diário · vendas por Região: Sul -95 (66,7% da variação), Norte 50, antes sem dados, Leste sem dados, antes 20",
			"Caiu &lt;i&gt;muito&lt;/i&gt;", "Um modelo de IA escreveu", "Países &lt;b&gt;", "1.234,50", "Mostrando 1 de 1.200 linhas", "Não foi possível mostrar esta análise.", "Nenhuma linha.",
			"vendas.csv", "vendas.xlsx (6 MB) passa do limite de 5 MB", "Os arquivos não têm todas as linhas de: Países",
		}},
	} {
		if result := sender.Send(lang.WithLocale(within(client), c.language), emails("ana@example.com"), c.message); !result.OK {
			t.Fatalf("got %+v", result)
		}
		all := sent.Emails()
		email := all[len(all)-1]
		if email.Subject != c.subject || !email.HasTo("ana@example.com") {
			t.Errorf("the subject is %q", email.Subject)
		}
		for _, want := range c.want {
			if !strings.Contains(email.HTML, want) && !strings.Contains(strings.ReplaceAll(email.HTML, "&#43;", "+"), want) {
				t.Errorf("%s: no %q in\n%s", c.language, want, email.Text)
			}
		}
		if len(email.Attachments) != len(c.message.Files) {
			t.Errorf("%d attachments", len(email.Attachments))
		}
	}
}

// relay is a mail server that has an answer for each recipient, and then takes it.
func relay(t *testing.T, answers map[string][]string) (port string, served *[]string) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	served = &[]string{}
	talk := func(connection net.Conn) {
		defer connection.Close()
		reader := bufio.NewReader(connection)
		say := func(text string) { fmt.Fprint(connection, text+"\r\n") }
		say("220 ready")
		to := ""
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				return
			}
			switch line = strings.TrimSpace(line); {
			case strings.HasPrefix(line, "RCPT TO:"):
				to = strings.Trim(line[len("RCPT TO:"):], "<>")
				if left := answers[to]; len(left) > 0 {
					answers[to] = left[1:]
					say(left[0])
					continue
				}
				say("250 ok")
			case line == "DATA":
				say("354 go")
				for line != ".\r\n" {
					if line, err = reader.ReadString('\n'); err != nil {
						return
					}
				}
				*served = append(*served, to)
				say("250 ok")
			default:
				say("250 ok")
			}
		}
	}
	go func() {
		for {
			connection, err := listener.Accept()
			if err != nil {
				return
			}
			talk(connection) // one at a time, as they are sent
		}
	}()
	_, port, _ = net.SplitHostPort(listener.Addr().String())

	return port, served
}

func TestEveryRecipientGetsOneEmail(t *testing.T) {
	port, served := relay(t, map[string][]string{
		"gone@example.com": {"550 no such user gone@example.com"},
		"busy@example.com": {"451 try later", "451 try later"},
		"ana@example.com":  nil,
	})
	client := tests.New(t, map[string]string{"MAIL_MAILER": "smtp", "MAIL_HOST": "127.0.0.1", "MAIL_PORT": port})
	sender := notify.NewSender(&network.Guard{}, settings)

	// PHP stopped at the first that failed, and wrote again to those already served.
	result := sender.Send(within(client), emails("gone@example.com", "ana@example.com", "busy@example.com"), check)
	if result.OK || result.Attempts != 3 || *result.Error != "1 of 3 recipients not served: SMTP 550" {
		t.Errorf("got %+v %q", result, *result.Error)
	}
	if got := strings.Join(*served, " "); got != "ana@example.com busy@example.com" {
		t.Errorf("served %s", got)
	}

	if result := sender.Send(within(client), emails("ana@example.com"), check); !result.OK || result.Attempts != 1 {
		t.Errorf("got %+v", result)
	}
	if result := sender.Send(within(client), emails(), check); result.OK || result.Attempts != 1 {
		t.Errorf("got %+v", result)
	}
}

func TestAMailServerThatIsDown(t *testing.T) {
	client := tests.New(t, map[string]string{"MAIL_MAILER": "smtp", "MAIL_HOST": "127.0.0.1", "MAIL_PORT": "1"})
	result := notify.NewSender(&network.Guard{}, settings).Send(within(client), emails("ana@example.com"), check)
	if result.OK || result.Attempts != 3 || *result.Error != "1 of 1 recipients not served: The server refused the connection." {
		t.Errorf("got %+v %q", result, *result.Error)
	}
}
