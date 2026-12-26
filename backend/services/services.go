package services

import (
	"cmp"
	"context"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/console"

	"app/engine/chart"
	"app/engine/document"
	"app/engine/lake"
	"app/engine/llm"
	"app/engine/network"
	"app/engine/paper"
	"app/engine/runner"
	"app/ldap"
	"app/metrics"
	"app/notify"
	"app/oidc"
	"app/sources"
)

type Services struct {
	Settings Settings
	// CacheStore is where the cache is: database, redis or memory.
	CacheStore string
	// Run runs a command in this process.
	Run func(ctx context.Context, c *console.Console, args ...string) error
	// Databases are the ones of the customers.
	Databases *sources.Databases
	// OIDC is the identity provider of the installation.
	OIDC *oidc.Client
	// LDAP is the directory whose passwords work here.
	LDAP *ldap.Client
	// Guard decides which addresses the server may call, and Sender delivers messages.
	Guard *network.Guard
	// LiveData asks for quotes and the weather. It is nil when the installation does not want that.
	LiveData *http.Client
	Sender   *notify.Sender
	// Accounts talks to the services whose accounts are read here.
	Accounts *Accounts
	// Models are asked with the key of a person or of an organization.
	Models    *llm.Client
	Providers []llm.Provider
	// Metrics is nil when nobody wants them.
	Metrics *metrics.Metrics
	// KeyRequests are the ones of the keys of the API that nobody wrote yet.
	KeyRequests *Tally
	// Paper makes PDF files. It is nil where its program is not installed.
	Paper *paper.Press
	// Converter makes a PDF of a document of a word processor. It is nil where there is none.
	Converter *document.Converter
	// Lake is the engine of the copies of whole tables, or nil in an installation without it.
	Lake *lake.Client
	// Runner runs the Python of the transforms, or nil in an installation without it.
	Runner *runner.Client
	// Charts draws cards. It is nil where the compiled frontend is not beside the program.
	Charts *chart.Painter
}

// Accounts is how to reach other services. A test puts its own server in the place of theirs.
type Accounts struct {
	HTTP    *http.Client
	Secrets *http.Client   // for a request with a credential
	Files   *http.Client   // for a request that sends or brings a video
	Guard   *network.Guard // for what does not go over HTTP
	Bases   map[string]string
	Sleep   func(context.Context, time.Duration) error
}

// accounts keeps the network of the installation closed unless somebody opens it for this:
// whoever types an address there chooses where the server calls.
func accounts(private bool, most, file int64) *Accounts {
	const patience = 2 * time.Minute

	guard := &network.Guard{BlockPrivate: !private}

	files := network.ClientForSecrets(guard, patience, file)
	files.Timeout = PostUpload

	return &Accounts{HTTP: network.ClientFor(guard, patience, most), Secrets: network.ClientForSecrets(guard, patience, most), Files: files, Guard: guard}
}

func New(env *config.Env, app *laravel.App) Services {
	read := settings(env)
	var counts *metrics.Metrics
	if read.Metrics {
		counts = metrics.New()
	}
	ofSources := sourceSettings(env, app.Config().Database)
	ofSources.Observe = counts.Queried
	guard := &network.Guard{BlockPrivate: env.Bool("MD_BLOCK_PRIVATE_NETWORKS", false)}
	var ofLake *lake.Client
	if read.Lake.Socket != "" {
		ofLake = lake.Dial(read.Lake.Root, read.Lake.Socket)
	}
	var ofRunner *runner.Client
	if read.Runner != "" {
		ofRunner = runner.Dial(read.Runner)
	}
	// Without one of these, who asks for a PDF is told.
	press, _ := paper.Find(read.Paper.Program, read.Paper.Limits)
	beside := filepath.Join(app.Config().App.BasePath, "frontend", "server", "charts.js")
	painter, _ := chart.Find(cmp.Or(read.Charts.Path, beside), read.Charts.Limits)

	address := func(name, usual string) string { return strings.TrimRight(env.String(name, usual), "/") }

	// It only calls addresses that are written here, which are never of the internal network.
	var ofLive *http.Client
	if env.Bool("MD_LIVE_DATA", true) {
		ofLive = network.Client(&network.Guard{BlockPrivate: true}, 10*time.Second)
	}

	return Services{
		LiveData:   ofLive,
		Settings:   read,
		CacheStore: app.Config().Cache.Store,
		Run:        app.Call,
		Databases:  sources.New(ofSources),
		OIDC:       oidc.New(oidcSettings(env, read.URL)),
		LDAP:       ldap.New(ldapSettings(env)),
		Guard:      guard,
		Sender:     notify.NewSender(guard, read.Notify),
		Accounts:   accounts(env.Bool("MD_CONNECTORS_PRIVATE_NETWORKS", false), max(64<<20, int64(read.UploadKB)<<10+1), read.Posts.FileBytes+1),
		Models:     &llm.Client{HTTP: network.ClientForSecrets(guard, 0, llm.MaxStream), Timeout: read.AI.Timeout},
		Providers: llm.Providers(llm.Addresses{
			OpenRouter: address("OPENROUTER_URL", "https://openrouter.ai/api/v1"),
			MiniMax:    address("MINIMAX_URL", "https://api.minimax.io/v1"),
			Anthropic:  address("ANTHROPIC_URL", "https://api.anthropic.com/v1"),
			OpenAI:     address("OPENAI_URL", "https://api.openai.com/v1"),
			Gemini:     address("GEMINI_URL", "https://generativelanguage.googleapis.com/v1beta/openai"),
			Bedrock:    address("BEDROCK_URL", "https://bedrock-runtime.{region}.amazonaws.com"),
		}),
		Metrics:     counts,
		KeyRequests: &Tally{},
		Paper:       press,
		Converter:   document.NewConverter(read.Converter),
		Lake:        ofLake,
		Runner:      ofRunner,
		Charts:      painter,
	}
}

func From(ctx context.Context) *Services {
	return laravel.ServicesOf[*Services](ctx)
}
