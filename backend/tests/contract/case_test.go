// Package contract sends the requests recorded from the PHP backend to the ported
// routes and expects the same answers and the same rows. docs/api-contract.md describes
// the recording.
package contract

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"app/engine/ordered"
)

type recorded struct {
	dir         string
	Name        string                    `json:"-"`
	Test        string                    `json:"test"`
	Now         time.Time                 `json:"now"`
	ClockFrozen bool                      `json:"clockFrozen"`
	Config      map[string]jsontext.Value `json:"config"`
	Databases   map[string]string         `json:"databases"` // files of customers, and where they are recorded
	Before      jsontext.Value            `json:"before"`
	Route       string                    `json:"route"`
	Request     struct {
		Method     string                    `json:"method"`
		URI        string                    `json:"uri"`
		Headers    map[string]any            `json:"headers"`
		Body       *body                     `json:"body"`
		Parameters jsontext.Value            `json:"parameters"` // fields of a form
		Files      map[string]jsontext.Value `json:"files"`
	} `json:"request"`
	Actor *struct {
		ID int64 `json:"id"`
	} `json:"actor"`
	Response struct {
		Status  int            `json:"status"`
		Headers map[string]any `json:"headers"`
		Body    *body          `json:"body"`
	} `json:"response"`
	Changes jsontext.Value   `json:"changes"`
	last    map[string]int64 // the last id of each table before the case
	// Outgoing is what the server asked of others, and what they answered.
	Outgoing []struct {
		Method   string `json:"method"`
		URL      string `json:"url"`
		Response struct {
			Status int   `json:"status"`
			Body   *body `json:"body"`
		} `json:"response"`
	} `json:"outgoing"`
}

// upload is a file of a form.
type upload struct {
	Name     string `json:"name"`
	Contents []byte `json:"base64"`
}

type body struct {
	Kind  string `json:"kind"`
	Value string `json:"value"`
}

var parameter = regexp.MustCompile(`\{[^}]+\}`)

// shape makes routes comparable between routers: parameters have other names.
func shape(method, uri string) string {
	return method + " /" + strings.Trim(parameter.ReplaceAllString(uri, "{}"), "/")
}

// load returns the cases of the routes in shapes that PHP itself can repeat, and the ones
// where only a language model was missing for it.
func load(t *testing.T, dir string, shapes map[string]bool) []recorded {
	t.Helper()
	repeats := map[string]bool{}
	summaries, _ := filepath.Glob(filepath.Join(dir, "replay-*.json"))
	for _, path := range summaries {
		var summary struct {
			Cases map[string]string `json:"cases"`
		}
		read(t, path, &summary)
		for name, result := range summary.Cases {
			repeats[name] = strings.HasPrefix(result, "same")
		}
	}

	root := filepath.Join(dir, "cases")
	var cases []recorded
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || filepath.Ext(path) != ".json" {
			return err
		}
		name, _ := filepath.Rel(root, path)
		var c recorded
		if !repeats[filepath.ToSlash(name)] {
			if !modelled.MatchString(filepath.ToSlash(name)) {
				return nil
			}
			read(t, path, &c)
			if !c.asksModel() || c.Response.Status != http.StatusOK {
				return nil
			}
		}
		read(t, path, &c)
		if shapes[shape(c.Request.Method, c.Route)] {
			c.Name = strings.TrimSuffix(filepath.ToSlash(name), ".json")
			cases = append(cases, c)
		}

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(cases) == 0 {
		t.Fatal("the recording has no case for the ported routes")
	}

	return cases
}

func read(t *testing.T, path string, into any) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(modernOperators(data), into, jsontext.AllowInvalidUTF8(true), jsontext.AllowDuplicateNames(true)); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
}

var (
	ulid      = regexp.MustCompile(`(?i)\b01[0-9a-hjkmnp-tv-z]{24}\b`)
	generated = regexp.MustCompile(`\b(?:[0-9a-f]{64}|[0-9a-f]{40}|[0-9a-f]{32})\b|\bmd(?:mcp|scim)_[0-9a-f]+|\b\d+\|[A-Za-z0-9]{48}\b|\bey[\w-]+\.[\w-]+\.[\w-]+|\$2[aby]\$\d\d\$[./A-Za-z0-9]{53}`)
	// What is wrong with a formula, for the page to write it in the language of the person.
	why = regexp.MustCompile(`("token":(?:null|"[^"]*")),"reason":"\w+"`)
	// PHP found out why a query failed each time it showed it.
	reasoned  = regexp.MustCompile(`,"error_code":(null|"[^"]*"),"error_hint":(null|"[^"]*")`)
	took      = regexp.MustCompile(`"(durationMs|duration_ms|exec_ms|render_ms|elapsedMs|execMs|latencyMs|ms)":\s*[\d.]+`)
	encrypted = regexp.MustCompile(`\beyJpdiI6[\w+/]+=*`)
	// What a database says of itself and of an error is in the words of its driver.
	spoken = regexp.MustCompile(`"(driverMessage|error)":\s*"(?:[^"\\]|\\.)*"`)
	sqlite = regexp.MustCompile(`\b3\.\d\d\.\d+\b`)
	// A table of a model without a schema has no key for it, which gives another hash.
	// The file of the example has the name of its organization, and in PHP a random one.
	example = regexp.MustCompile(`(?:[^"]*/(?:demo/business|samples)/)?(?:org_[0-9a-z]{26}|[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12})\.sqlite"`)
	hashed  = regexp.MustCompile(`"(definition_hash|specHash|spec_hash|contentHash|content_hash)":"\w+"`)
	// News: whether to show the button.
	passwords = regexp.MustCompile(`"passwordMin":\d+,"passwordReset":\w+,`)
	discard   = regexp.MustCompile(`"canDiscard":\w+,`)
	noSchema  = regexp.MustCompile(`,?\\?"schema\\?":null`)
	printed   = regexp.MustCompile(`"fingerprint":"[0-9a-f]+"`) // of the contents, not of when they changed
	limited   = regexp.MustCompile(`\\nLIMIT (\d+)"`)
	// PHP did not tell on which dashboard a visitor saw a card.
	onBoard = regexp.MustCompile(`\\"dashboardId\\":\\"[^"]*\\",(\\"(?:jti|linkId)\\")`)
	twice   = regexp.MustCompile(`LIMIT (\d+) limit (\d+)"`)
	wrapped = regexp.MustCompile(`SELECT \* FROM \((.*?)\\n\) AS __md LIMIT (\d+)`)
	// PHP wrote an object with nothing in it as a list, and kept what a widget does not say.
	empty    = regexp.MustCompile(`"(readerNotes|datasets)":\[\]`)
	unsaid   = regexp.MustCompile(`\\*"(?:default\\*":null|filters\\*":\[\]|orderBy\\*":\[\]|params\\*":\[\]|map\\*":\[\]|compact\\*":false|style\\*":(?:\{\}|\[\])),|,?\\*"(?:default\\*":null|filters\\*":\[\]|orderBy\\*":\[\]|params\\*":\[\]|map\\*":\[\]|compact\\*":false|style\\*":(?:\{\}|\[\]))`)
	explicit = regexp.MustCompile(`"kind":"widget",`)
	// It left out the bars and slices without a label, with their values.
	unlabeled = regexp.MustCompile(`\{"label":"","value":[^}]*\},|,?\{"label":"","value":[^}]*\}`)
	// It headed the columns of a model with their internal names, and not with their labels.
	headed = regexp.MustCompile(`("key":"\w+"),"label":"[^"]*"`)
	placed = regexp.MustCompile(`"widgets":\[(\{"kind":"\w+","name":"[^"]*","ulid":"\w+"\},?)+\]`)
	// PHP told the moment when a whole day began, which depends on where one is.
	wholeDay = regexp.MustCompile(`("allDay":true,"at":"[\d-]*","atUtc":)"[^"]*"`)
	// named are the parts of the stream of the assistant, which PHP named with a ULID.
	uuid   = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}`)
	named  = regexp.MustCompile(`"type":"(start|text-start|text-delta|text-end)","(messageId|id)":"[^"]*"`)
	moment = regexp.MustCompile(`\d{4}-\d\d-\d\d[ T]\d\d:\d\d:\d\d`)
)

// comparable replaces what each run makes anew. What the database had before stays.
func (c *recorded) comparable(text string) string {
	known := string(c.Before)
	text = example.ReplaceAllString(text, `<file>"`)
	seen := map[string]int{}
	// PHP gave the widgets of a public page in the order that the database read them.
	text = placed.ReplaceAllStringFunc(text, func(value string) string {
		widgets := strings.SplitAfter(strings.TrimSuffix(strings.TrimPrefix(value, `"widgets":[`), "]")+",", "},")
		slices.Sort(widgets)

		return `"widgets":[` + strings.Join(widgets, "") + "]"
	})
	text = ulid.ReplaceAllStringFunc(text, func(id string) string {
		if strings.Contains(known, id) {
			return id
		}
		id = strings.ToLower(id)
		if seen[id] == 0 {
			seen[id] = len(seen) + 1
		}

		return "<ulid:" + strconv.Itoa(seen[id]) + ">"
	})
	text = uuid.ReplaceAllStringFunc(text, func(id string) string {
		if strings.Contains(known, id) {
			return id
		}
		if seen[id] == 0 {
			seen[id] = len(seen) + 1
		}

		return "<uuid:" + strconv.Itoa(seen[id]) + ">"
	})
	text = hashed.ReplaceAllString(text, `"$1":"<hash>"`)
	text = remembered.ReplaceAllString(text, `"state":"<hash>"`)
	text = printed.ReplaceAllString(text, `"fingerprint":"<hash>"`)
	text = generated.ReplaceAllStringFunc(text, func(value string) string {
		if strings.Contains(known, value) {
			return value
		}

		return "<generated>"
	})
	// The clock of the recording moved on between the start of the case and its rows.
	text = moment.ReplaceAllStringFunc(text, func(value string) string {
		at, err := time.Parse(time.DateTime, strings.Replace(value, "T", " ", 1))
		if err == nil && at.Sub(c.Now).Abs() < 3*time.Second {
			return "<now>"
		}

		return value
	})

	text = encrypted.ReplaceAllStringFunc(text, func(value string) string {
		if strings.Contains(known, value) {
			return value
		}

		return "<encrypted>"
	})
	text = noSchema.ReplaceAllString(text, "")
	text = unanswered.ReplaceAllString(text, "")
	if fromModel.MatchString(text) {
		// A copy has the rows that the joins repeated, so what is said about them stays
		// true. PHP said it only when the source answered.
		text = joins.ReplaceAllString(text, "")
	}
	text = discard.ReplaceAllString(text, "")
	text = passwords.ReplaceAllString(text, "")
	// PHP gave a password that nobody knew to who only signs in at a provider.
	text = strings.ReplaceAll(text, `"password":""`, `"password":"<generated>"`)
	text = explicit.ReplaceAllString(text, "")
	text = strings.ReplaceAll(text, `\\/`, "/") // in the JSON inside of a column
	text = empty.ReplaceAllString(text, `"$1":{}`)
	text = strings.NewReplacer(`"params_json":"[]"`, `"params_json":"{}"`, `"settings":"[]"`, `"settings":"{}"`).Replace(text)
	text = reasoned.ReplaceAllString(text, "")
	text = why.ReplaceAllString(text, "$1")
	text = strings.ReplaceAll(text, `"params":[],"subject"`, `"params":{},"subject"`)
	text = onBoard.ReplaceAllString(text, `$1`)
	text = unsaid.ReplaceAllString(text, "")
	text = unlabeled.ReplaceAllString(text, "")
	text = headed.ReplaceAllString(text, "$1")
	text = spoken.ReplaceAllString(text, `"$1":"<driver>"`)
	text = sqlite.ReplaceAllString(text, "<sqlite>")
	// The limit goes in the statement itself: around it, MariaDB forgets the order.
	text = wrapped.ReplaceAllString(text, `$1\nLIMIT $2`)
	// PHP wrote the statements that it reads tables with in two ways.
	text = strings.ReplaceAll(limited.ReplaceAllString(text, ` limit $1"`), "__md_sample", "md_scope_sample")
	// A statement that already has a lower limit of its own needs no other.
	text = twice.ReplaceAllStringFunc(text, func(value string) string {
		limits := twice.FindStringSubmatch(value)
		own, _ := strconv.Atoi(limits[1])
		if other, _ := strconv.Atoi(limits[2]); own < other {
			return "LIMIT " + limits[1] + `"`
		}

		return value
	})

	// PHP did not write how long a query that failed took.
	text = strings.ReplaceAll(text, `"status":"error","row_count":null,"exec_ms":null`, `"status":"error","row_count":null,"exec_ms":0`)

	text = strings.ReplaceAll(text, `,\"citations\":[]`, "") // of a message of the assistant, which has none
	text = wholeDay.ReplaceAllString(text, "${1}null")
	text = named.ReplaceAllString(text, `"type":"$1","$2":"<id>"`)

	return took.ReplaceAllString(text, `"$1":0`)
}

// told is what a tool said in an answer of MCP, without what the protocol adds, which each
// version of it changes. Any other answer stays as it is.
func told(text string) string {
	var answer struct {
		Result struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
			Failed bool `json:"isError"`
		} `json:"result"`
	}
	if !strings.HasPrefix(text, `{"jsonrpc"`) || json.Unmarshal([]byte(text), &answer) != nil || len(answer.Result.Content) != 1 {
		return text
	}

	return fmt.Sprintf(`{"data":%s,"failed":%t}`, answer.Result.Content[0].Text, answer.Result.Failed)
}

// newFields are the ones in data that PHP did not answer, by the route.
var newFields = map[string][]string{
	// The page tells which days "last-30-days" are.
	"GET /api/embed/v1/dashboards/{}":  {"timezone"},
	"GET /api/public/v1/dashboards/{}": {"timezone"},
	// A link may be of one card, have a password and a last day, and counts who opened it.
	"GET /api/v1/dashboards/{}/public-link":  linkFields,
	"POST /api/v1/dashboards/{}/public-link": linkFields,
	"GET /api/v1/embed-tokens":               {"can", "goals", "widget"},
	// A person may connect a program, which chooses scopes and not tools.
	"GET /api/v1/mcp/config":      {"everyone"},
	"GET /api/v1/mcp/tokens":      {"mine", "scopes"},
	"POST /api/v1/mcp/tokens":     {"mine", "scopes"},
	"PATCH /api/v1/mcp/tokens/{}": {"mine", "scopes"},
	// An account of a language model may have an address and a smaller model.
	"PUT /api/v1/me/llm-keys/{}": {"asks", "inUse", "keyless", "listsModels", "place", "ready", "smallModel"},
	// A snippet may have names for who inserts it to choose.
	"GET /api/v1/snippets":      {"params"},
	"POST /api/v1/snippets":     {"params"},
	"GET /api/v1/snippets/{}":   {"params"},
	"PATCH /api/v1/snippets/{}": {"params"},
	// A widget may live only in one dashboard, out of the list of the library.
	"GET /api/v1/widgets":      {"dashboard"},
	"POST /api/v1/widgets":     {"dashboard"},
	"GET /api/v1/widgets/{}":   {"dashboard"},
	"PATCH /api/v1/widgets/{}": {"dashboard"},

	"GET /api/v1/dashboards/{}/subscriptions":      ofSubscriptions,
	"POST /api/v1/dashboards/{}/subscriptions":     ofSubscriptions,
	"PATCH /api/v1/dashboards/{}/subscriptions/{}": ofSubscriptions,
}

var linkFields = []string{"goals", "hasPassword", "lastDay", "lastVisitedAt", "over", "visits", "widget"}

var ofSubscriptions = []string{"filters", "charts", "onlyWithRows", "subject", "replyTo"}

// goneFields are the ones in data that PHP answered and Go does not, by the route.
var goneFields = map[string][]string{
	// They had the names of what the author leaves out of a card, and no page used them.
	"GET /api/embed/v1/widgets/{}/render":                {"columns"},
	"GET /api/public/v1/dashboards/{}/widgets/{}/render": {"columns"},
}

func without(t *testing.T, fields []string, text string) string {
	t.Helper()
	if fields == nil || !strings.HasPrefix(text, `{"data"`) {
		return text
	}
	answer, err := ordered.Decode([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	known := func(data any) any {
		row, ok := data.(*ordered.Map)
		if !ok {
			return data
		}
		left := &ordered.Map{}
		for name, value := range row.All() {
			if !slices.Contains(fields, name) {
				left.Set(name, value)
			}
		}

		return left
	}
	data, _ := answer.(*ordered.Map).Get("data")
	if rows, ok := data.([]any); ok {
		for i, row := range rows {
			rows[i] = known(row)
		}
	}
	answer.(*ordered.Map).Set("data", known(data))
	left, err := plain(answer)
	if err != nil {
		t.Fatal(err)
	}

	return string(left)
}

// written returns JSON with one spelling for its strings and no spaces. In an answer that
// is not an error the order of the keys does not matter. {} against [] always does.
func written(text string) string {
	if strings.HasPrefix(text, "data: ") { // a stream has one in each event
		var events strings.Builder
		for line := range strings.Lines(text) {
			data, _ := strings.CutPrefix(line, "data: ")
			events.WriteString(written(strings.TrimSpace(data)) + "\n")
		}

		return events.String()
	}
	value := jsontext.Value(text)
	if err := value.Format(
		jsontext.AllowInvalidUTF8(true), jsontext.AllowDuplicateNames(true),
		jsontext.ReorderRawObjects(strings.HasPrefix(text, `{"data"`)),
	); err != nil {
		return text
	}

	return string(value)
}

// plainNumber is a format that says nothing. PHP left it out of an average.
var plainNumber = regexp.MustCompile(`"format":\{"kind":"number"\},|,"format":\{"kind":"number"\}`)

// missing are the places of a series that are zero because there was no number. PHP did not
// tell them from the ones that are zero.
var missing = regexp.MustCompile(`,"missing":\[[0-9,]+\]`)

// pace is how a gauge is doing against its goal. PHP left that to whoever read it.
var pace = regexp.MustCompile(`,"pace":\{[^{}]*"state":"[a-z_]+"\}`)

// seal is of the settings of a connection, for whoever decides who reads it. PHP could not
// turn the rules on, and said so.
var seal = regexp.MustCompile(`,"seal":"[^"]*"`)

// downloads tells whether results may leave in a file, which PHP let everybody do.
var downloads = regexp.MustCompile(`,"downloads":(true|false)`)

// asked is what the assistant and the programs have now: the limit and the tools of a group,
// and an answer that has an id,
// for the person to say what they thought of it.
var asked = regexp.MustCompile(`"rating":null,|"assistantMonthly":null,|"agentTools":null,`)

// logouts are where a provider of SAML tells that somebody left everywhere.
var logouts = regexp.MustCompile(`\s*<md:SingleLogoutService [^>]*/>`)

var finished = regexp.MustCompile(`("type":"finish"),"messageId":"[^"]+"`)

// dates are how the labels, the headers and the columns with dates are written, which PHP
// left as the database gave them.
var dates = regexp.MustCompile(`"(labelFormat|format)":\{("date":"\w+",)?"kind":"date"(,"date":"\w+")?\},?|"(row|col)Formats":\[[^\]]*\],?`)

// owned is who answers for a model or a widget, with the segments of a model. PHP had neither.
var owned = regexp.MustCompile(`"owner":(?:null|\{"\w+":"[^"]*","\w+":"[^"]*"\}),|"segments":(?:\[\]|\{\}),|,"segments":(?:\[\]|\{\})`)

// curated is what a table and a model have for whoever looks for data.
var curated = regexp.MustCompile(`"internal":false,"kind":null,|"library":false,|"searchField":null,`)

// more are the lists that have grown.
var more = strings.NewReplacer(
	"trend, stages, pie, waterfall, heatmap, calendar, map_br, map_points, radar, treemap, sunburst, sankey, boxplot, gantt.", "trend, stages.",
	"in:pt-BR,en,es,fr", "in:pt-BR,en,es",
	"in:email,slack,webhook,telegram,discord,slack_app,whatsapp", "in:email,slack,webhook",
	"one email recipient, one group or one notification channel", "one email recipient or one notification channel",
	"quantity, duration,", "quantity,", `"quantity","duration"`, `"quantity"`,
	`"snippet","term","goal","letterhead","region"`, `"snippet"`, "snippet,term,goal,letterhead,region,", "snippet,",
	"get_glossary,list_goals,get_goal_progress,get_dataset_usage,list_versions,restore_version,", "", "list_customers,compare_customers,", "", "list_metrics,", "", "search_records,", "",
)

// alike leaves out that the numbers of a column do not add up, which PHP did not say: it
// added averages up in the total of a table.
func alike(want, got string) (string, string) {
	const said = `,"noSum":true`
	for _, added := range []*regexp.Regexp{downloads, missing, pace, seal, asked, logouts} {
		got = added.ReplaceAllString(got, "")
	}
	got = finished.ReplaceAllString(owned.ReplaceAllString(more.Replace(got), ""), "$1")
	got = curated.ReplaceAllString(got, "")
	want = strings.ReplaceAll(want, `"activationAvailable":false,`, "")
	if dates.MatchString(got) {
		got = strings.ReplaceAll(dates.ReplaceAllString(got, ""), ",}", "}")
	}
	if !strings.Contains(got, said) {
		return want, got
	}

	return plainNumber.ReplaceAllString(want, ""), plainNumber.ReplaceAllString(strings.ReplaceAll(got, said, ""), "")
}
