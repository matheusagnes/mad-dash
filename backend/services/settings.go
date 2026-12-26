package services

import (
	"cmp"
	"errors"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"go.laravel.com/config"

	"app/captcha"
	"app/catalog"
	"app/copies"
	"app/engine/block"
	"app/engine/chart"
	"app/engine/connector"
	"app/engine/insight"
	"app/engine/intake"
	"app/engine/kit"
	"app/engine/lineage"
	"app/engine/llm"
	"app/engine/model"
	"app/engine/network"
	"app/engine/paper"
	"app/engine/places"
	"app/engine/transport"
	"app/ldap"
	"app/models"
	"app/notify"
	"app/oidc"
	"app/sources"
)

// Settings are the MD_* variables of an installation, with the names and defaults of
// config/mad-dash.php and config/demo.php.
type Settings struct {
	Key string // APP_KEY, to sign what goes out and has to come back
	// PreviousKeys are the ones that it had before, from APP_PREVIOUS_KEYS. The framework opens with
	// them what was encrypted then.
	PreviousKeys []string

	RegistrationEnabled bool // MD_REGISTRATION_ENABLED
	AuthPerMinute       int  // MD_AUTH_PER_MINUTE
	Sessions            SessionSettings
	Passwords           PasswordSettings
	SignInAge           time.Duration // MD_SIGN_IN_RETENTION_DAYS, until a sign-in is forgotten
	Referrals           bool          // MD_REFERRALS, whether organizations have a link to bring others
	SocialSignUp        bool          // MD_SOCIAL_SIGN_UP, an account for whoever comes from Google, Microsoft or GitHub
	Captcha             captcha.Settings
	BehindProxy         bool // MD_TRUSTED_PROXIES has some
	SendsEmail          bool // MAIL_MAILER, unless it only writes them in the log

	Demo                bool          // MD_DEMO_MODE
	DemoLasts           time.Duration // MD_DEMO_MINUTES, from 5 to 120
	DemoSessions        int           // MD_DEMO_MAX_SESSIONS, from 1 to 500, also the ones that are over
	DemoStartsPerMinute int           // MD_DEMO_STARTS_PER_MINUTE, from 1 to 10

	// BrandOrganization is the slug of the one whose brand is in the page to sign in:
	// MD_BRAND_ORGANIZATION.
	BrandOrganization string

	SetupFile string // MD_SETUP_FILE, the organizations that are made when there are none with their names

	URL       string // APP_URL
	StudioURL string // MD_STUDIO_URL
	AgentsURL string // MD_MCP_URL, where programs find this server

	SCIMPageSize int // MD_SCIM_PAGE_SIZE

	OIDCLabel     string        // MD_OIDC_BUTTON_LABEL
	OIDCHandshake time.Duration // MD_OIDC_HANDSHAKE_TTL
	SAMLHandshake time.Duration // MD_SAML_HANDSHAKE_TTL
	HostSession   time.Duration // MD_HOST_SESSION_TTL
	// SAMLOnLogin shows the names of the organizations that have SAML to whoever opens
	// the sign-in page.
	SAMLOnLogin bool // MD_SAML_SHOW_ON_LOGIN

	TrustedIPs []string // MD_OBSERVABILITY_TRUSTED_IPS
	ProbeToken string   // MD_PROBE_TOKEN
	ReadyQueue string   // MD_READY_QUEUE

	Metrics       bool     // MD_METRICS_ENABLED
	MetricsToken  string   // MD_METRICS_TOKEN
	MetricsQueues []string // MD_METRICS_QUEUES
	Recovery      RecoverySettings

	PreviewRows     int    // MD_PREVIEW_ROWS
	Runner          string // MD_RUNNER_SOCKET, where the Python of the transforms runs
	RenderRows      int    // MD_RENDER_ROWS
	Exports         ExportSettings
	Paper           PaperSettings
	Converter       string // MD_CONVERTER_URL: a Gotenberg, or nothing
	Charts          ChartSettings
	Pictures        PictureSettings
	Pivot           block.Limits  // MD_PIVOT_ROWS, MD_PIVOT_COLS, MD_PIVOT_CELLS
	Currency        string        // MD_DEFAULT_CURRENCY, of the amounts whose currency nobody said
	FieldValuesRows int           // MD_FIELD_VALUES_ROWS
	UploadKB        int           // MD_UPLOAD_MAX_KB
	PictureKB       int           // MD_PICTURE_MAX_KB
	Upload          intake.Limits // MD_UPLOAD_MAX_ROWS, MD_UPLOAD_MAX_COLUMNS
	TimelineEvents  int           // MD_TIMELINES_MAX_EVENTS_PER_BLOCK
	ImportRows      int           // MD_TIMELINES_IMPORT_MAX_ROWS
	BrowseRows      int           // MD_BROWSE_PAGE_SIZE, tables in a page of "Explore data"
	Probe           catalog.Limits
	TrashAge        time.Duration // MD_TRASH_RETENTION_DAYS, until what was deleted is erased
	HistoryAge      time.Duration // MD_QUERY_RUN_RETENTION_DAYS, until a query is forgotten
	AuditAge        time.Duration // MD_AUDIT_RETENTION_DAYS, until a line of the audit trail is forgotten
	CallsAge        time.Duration // MD_MCP_LOG_RETENTION_DAYS, until a call of an agent is forgotten
	WebhooksAge     time.Duration // MD_WEBHOOK_RETENTION_DAYS, until an event that was sent is forgotten
	TasksAge        time.Duration // MD_TASK_RETENTION_DAYS, until how a background task went is forgotten
	HistoryDays     int           // MD_QUERY_RUN_MAX_STATS_DAYS, at most in one summary
	Xray            kit.XrayLimits
	Lineage         lineage.Limits
	Copies          CopySettings
	Connectors      ConnectorSettings
	Posts           PostSettings
	Lake            LakeSettings
	Inspect         InspectSettings

	// For how long an answer is given again when nobody chose, at most, and when there is
	// a schedule to ask again.
	CacheAge, CacheMaxAge, CacheScheduledAge time.Duration // MD_CACHE_TTL, MD_CACHE_MAX_TTL, MD_CACHE_SCHEDULED_TTL

	Warm WarmSettings

	Usage UsageSettings
	Embed EmbedSettings
	// Sites are the ones whose pictures may be in a table, as https://name: MD_ALLOWED_SITES.
	Sites []string
	// Postal has where each postal code is, of the file in MD_POSTAL_CODES. It is nil without one,
	// and read by the first map that asks.
	Postal func() (*places.Postal, error)

	Notify   notify.Settings
	Channels int // MD_NOTIFY_MAX_CHANNELS, of an alert or a subscription
	Widgets  int // MD_MAIL_MAX_WIDGETS, of a dashboard that is sent

	WhatsAppDaily int // MD_WHATSAPP_DAILY, messages of an organization in one day, for each one is paid
	Insight       InsightSettings

	AI AISettings
}

// ConnectorSettings are about the accounts of other services that are read here.
type ConnectorSettings struct {
	// Apps are the ones that the installation registered, for the organizations without one of
	// their own. The names are MD_CONNECTOR_<app>_CLIENT_ID and MD_CONNECTOR_<app>_CLIENT_SECRET.
	Apps   map[string]*connector.App
	AtOnce int   // MD_CONNECTORS_AT_ONCE, tables being read in the whole installation
	Space  int64 // MD_CONNECTORS_MAX_MB, of the tables of a data source
}

// PostSettings are about what goes to the social networks.
type PostSettings struct {
	Directory string // of the pictures and videos, beside the one of the exports
	FileBytes int64  // MD_POST_FILE_MAX_MB
	Space     int64  // MD_POSTS_MAX_MB, of all the files of an organization
	// Late is how long after its time a post still goes out by itself. After it, a person is asked
	// again.
	Late time.Duration // MD_POSTS_LATE_MINUTES
}

// PostUpload is how long one request with a video may take, and PostJob all of them.
const (
	PostUpload = 15 * time.Minute
	PostJob    = 40 * time.Minute
)

// SessionSettings say when a session ends by itself.
type SessionSettings struct {
	Idle time.Duration // MD_SESSION_IDLE_MINUTES, without any request
	Age  time.Duration // MD_SESSION_MAX_HOURS, since the person signed in
}

// PasswordSettings are what a new password has to be.
type PasswordSettings struct {
	Min          int  // MD_PASSWORD_MIN, in characters
	RefuseCommon bool // MD_PASSWORD_REFUSE_COMMON
	// MaxAge is until a password has to be changed, or zero.
	MaxAge time.Duration // MD_PASSWORD_MAX_DAYS
}

// AISettings are about the language models, which people use with keys of their own.
type AISettings struct {
	Provider string        // MD_AI_PROVIDER, for who has no key yet
	Model    string        // MD_AI_MODEL, for who chose none
	Timeout  time.Duration // MD_AI_TIMEOUT, for each answer of a model

	// The next ones are for one turn of the chat.
	Steps  int           // MD_AI_MAX_STEPS, answers of the model
	Tokens int64         // MD_AI_MAX_TOKENS, for all of them and what was read for them
	Answer int           // MD_AI_MAX_OUTPUT_TOKENS, for each one
	Turn   time.Duration // MD_AI_TURN_TIMEOUT

	Slack string // SLACK_URL, of its API

	Studies  StudySettings
	Visitors VisitorSettings

	Digests       bool          // MD_AI_DIGEST_ENABLED, for a model to write about what moved
	DigestTimeout time.Duration // MD_AI_DIGEST_TIMEOUT
}

// StudySettings are for each research or presentation, which works by itself.
type StudySettings struct {
	Queries int           // MD_AI_STUDY_MAX_QUERIES, charts that it asks the databases for
	Tokens  int64         // MD_AI_STUDY_MAX_TOKENS
	Time    time.Duration // MD_AI_STUDY_TIMEOUT
}

// VisitorSettings are for the questions of people without an account, which the
// organization pays for. Zero is no limit.
type VisitorSettings struct {
	Steps         int           // MD_AI_EMBED_MAX_STEPS
	Timeout       time.Duration // MD_AI_EMBED_TIMEOUT, for all of them
	Question      int           // MD_AI_EMBED_MAX_QUESTION, in letters
	PerCredential int           // MD_AI_EMBED_PER_CREDENTIAL, each minute
	PerHome       int           // MD_AI_EMBED_PER_ORG, each minute
	Monthly       int64         // MD_AI_EMBED_MONTHLY, for the organization
	// MD_AI_EMBED_MAX_SERIES, MD_AI_EMBED_MAX_POINTS and MD_AI_EMBED_MAX_ROWS, of what the
	// model reads from a widget
	Series, Points, Rows int
}

// CopySettings are for the tables that answer in place of a data source: the copies of the
// models, and their rollups.
type CopySettings struct {
	Enabled      bool          // MD_MATERIALIZE_ENABLED
	Age          time.Duration // MD_MATERIALIZE_MAX_AGE_S, for how long one answers
	Limits       copies.Limits // MD_MATERIALIZE_MAX_ROWS and MD_MATERIALIZE_MAX_KB
	RollupRows   int           // MD_ROLLUP_MAX_ROWS
	Count        int           // MD_MATERIALIZE_MAX_DATASETS, that are made each time the hour is looked at
	Budget       time.Duration // MD_MATERIALIZE_BUDGET_S, for all of them
	RollupCount  int           // MD_ROLLUP_MAX
	RollupBudget time.Duration // MD_ROLLUP_BUDGET_S
}

// LakeSettings are for the copies of whole tables, which another program keeps. Nothing of
// them works without its socket.
type LakeSettings struct {
	Socket string // MD_LAKE_SOCKET
	Root   string // MD_LAKE_ROOT, the folder that both programs have
	// Copies are how many tables are read at the same time in the installation, and PerHome in
	// an organization.
	Copies, PerHome int           // MD_LAKE_COPIES and MD_LAKE_COPIES_PER_ORG
	PartRows        int           // MD_LAKE_PART_ROWS, that are read before saying how far it got
	Rows            int64         // MD_LAKE_MAX_ROWS, of one time that a table is copied
	Time            time.Duration // MD_LAKE_MAX_MINUTES, reading them
	Space           int64         // MD_LAKE_MAX_GB, of an organization
	Past            time.Duration // MD_LAKE_VERSIONS_DAYS, until the files of an old version are deleted
}

// InspectSettings are how much looking at whether a generated table came out right may cost.
type InspectSettings struct {
	Rows    int64         // MD_INSPECT_ROWS, that the numbers of a larger table are made of
	Columns int           // MD_INSPECT_COLUMNS, of a table
	Time    time.Duration // MD_INSPECT_SECONDS, for all of its queries
	Age     time.Duration // MD_INSPECT_TTL, for as long as no table is published
}

// WarmSettings are about asking for the numbers of a dashboard before people come.
type WarmSettings struct {
	Dashboards int           // MD_CACHE_WARM_MAX_DASHBOARDS, each time the hour is looked at
	Widgets    int           // MD_CACHE_WARM_MAX_WIDGETS, of a dashboard
	Budget     time.Duration // MD_CACHE_WARM_BUDGET_S, for a dashboard
}

// InsightSettings are about what is worth telling of a dashboard, and what looking for the
// reasons may cost.
type InsightSettings struct {
	// MD_AI_DIGEST_POP_THRESHOLD, MD_AI_DIGEST_Z_THRESHOLD, MD_AI_DIGEST_MIN_POINTS and
	// MD_AI_DIGEST_MAX_FINDINGS
	Limits insight.Limits
	Budget insight.Budget // MD_AI_DIGEST_MAX_DRILLS and MD_AI_DIGEST_DRILL_BUDGET
}

// RecoverySettings are about the backups that whoever runs the installation makes.
type RecoverySettings struct {
	File                    string // MD_RECOVERY_STATUS_FILE
	BackupHours, DrillHours int    // MD_BACKUP_MAX_AGE_HOURS and MD_RESTORE_DRILL_MAX_AGE_HOURS
}

// UsageSettings are about counting what people look at.
type UsageSettings struct {
	Enabled bool          // MD_USAGE_ENABLED
	Renders float64       // MD_USAGE_SAMPLE_RENDERS, the part of the renders that is counted
	Window  time.Duration // MD_USAGE_VIEW_DEDUPE_S, in which the same person opens a dashboard once
	Age     time.Duration // MD_USAGE_RETENTION_DAYS, until it is forgotten
}

// EmbedSettings are for the dashboards inside of other sites.
type EmbedSettings struct {
	Secret         string        // MD_EMBED_SECRET, or empty to use one that comes from APP_KEY
	PreviousSecret string        // MD_EMBED_PREVIOUS_SECRET, which still works while it is being replaced
	TTL            time.Duration // MD_EMBED_TTL, of a token that does not say how long it lasts
	MaxTTL         time.Duration // MD_EMBED_MAX_TTL
	Origins        []string      // MD_EMBED_ALLOWED_ORIGINS, for the dashboards that have none of their own
	AI             bool          // MD_AI_EMBED_ENABLED
}

func settings(env *config.Env) Settings {
	address := env.String("APP_URL", "http://localhost")
	currency := env.String("MD_DEFAULT_CURRENCY")
	if !slices.Contains(model.Currencies(), currency) {
		currency = "" // or no model could be made from a table
	}

	return Settings{
		Key: env.String("APP_KEY"), PreviousKeys: list(env.String("APP_PREVIOUS_KEYS")),

		RegistrationEnabled: env.Bool("MD_REGISTRATION_ENABLED", true),
		AuthPerMinute:       env.Int("MD_AUTH_PER_MINUTE", 5),
		Sessions: SessionSettings{
			// The last use is written down once a minute, so less than a few would end the
			// sessions of people who are working.
			Idle: time.Duration(max(5, env.Int("MD_SESSION_IDLE_MINUTES", 7*24*60))) * time.Minute,
			Age:  time.Duration(max(1, env.Int("MD_SESSION_MAX_HOURS", 30*24))) * time.Hour,
		},
		Passwords: PasswordSettings{
			Min:          within(env.Int("MD_PASSWORD_MIN", 8), 8, 64),
			RefuseCommon: env.Bool("MD_PASSWORD_REFUSE_COMMON", true),
			MaxAge:       time.Duration(max(0, env.Int("MD_PASSWORD_MAX_DAYS", 0))) * 24 * time.Hour,
		},
		SocialSignUp: env.Bool("MD_SOCIAL_SIGN_UP", false),
		Referrals:    env.Bool("MD_REFERRALS", false),
		Captcha:      captchaSettings(env),
		BehindProxy:  strings.TrimSpace(env.String("MD_TRUSTED_PROXIES")) != "",
		SignInAge:    days(env, "MD_SIGN_IN_RETENTION_DAYS", 90),
		SendsEmail:   env.String("MAIL_MAILER", "log") != "log",

		Demo:                env.Bool("MD_DEMO_MODE", false),
		DemoLasts:           time.Duration(within(env.Int("MD_DEMO_MINUTES", 30), 5, 120)) * time.Minute,
		DemoSessions:        within(env.Int("MD_DEMO_MAX_SESSIONS", 50), 1, 500),
		DemoStartsPerMinute: within(env.Int("MD_DEMO_STARTS_PER_MINUTE", 3), 1, 10),

		BrandOrganization: strings.TrimSpace(env.String("MD_BRAND_ORGANIZATION")),

		SetupFile: strings.TrimSpace(env.String("MD_SETUP_FILE")),

		URL:       strings.TrimRight(address, "/"),
		StudioURL: strings.TrimRight(env.String("MD_STUDIO_URL", address), "/"),
		AgentsURL: strings.TrimRight(env.String("MD_MCP_URL", address), "/"),

		SCIMPageSize: env.Int("MD_SCIM_PAGE_SIZE", 100),

		OIDCLabel:     cmp.Or(strings.TrimSpace(env.String("MD_OIDC_BUTTON_LABEL")), "SSO"),
		OIDCHandshake: time.Duration(env.Int("MD_OIDC_HANDSHAKE_TTL", 600)) * time.Second,
		SAMLHandshake: time.Duration(env.Int("MD_SAML_HANDSHAKE_TTL", 600)) * time.Second,
		HostSession:   time.Duration(env.Int("MD_HOST_SESSION_TTL", 3600)) * time.Second,
		SAMLOnLogin:   env.Bool("MD_SAML_SHOW_ON_LOGIN", true),

		Sites:  sites(env.String("MD_ALLOWED_SITES")),
		Postal: sync.OnceValues(func() (*places.Postal, error) { return places.OpenPostal(env.String("MD_POSTAL_CODES")) }),

		TrustedIPs: strings.Split(env.String("MD_OBSERVABILITY_TRUSTED_IPS", "127.0.0.1,::1"), ","),
		ProbeToken: env.String("MD_PROBE_TOKEN"),
		ReadyQueue: env.String("MD_READY_QUEUE", "default"),

		Metrics: env.Bool("MD_METRICS_ENABLED", false), MetricsToken: env.String("MD_METRICS_TOKEN"),
		MetricsQueues: list(env.String("MD_METRICS_QUEUES", "default")),
		Recovery: RecoverySettings{
			File:        env.String("MD_RECOVERY_STATUS_FILE"),
			BackupHours: max(1, env.Int("MD_BACKUP_MAX_AGE_HOURS", 48)), DrillHours: max(1, env.Int("MD_RESTORE_DRILL_MAX_AGE_HOURS", 720)),
		},

		PreviewRows:     env.Int("MD_PREVIEW_ROWS", 100),
		FieldValuesRows: env.Int("MD_FIELD_VALUES_ROWS", 200),
		UploadKB:        env.Int("MD_UPLOAD_MAX_KB", 10240),
		PictureKB:       env.Int("MD_PICTURE_MAX_KB", 2048),
		Upload: intake.Limits{
			Rows: env.Int("MD_UPLOAD_MAX_ROWS", 200_000), Columns: min(env.Int("MD_UPLOAD_MAX_COLUMNS", 200), widest), Expanded: 100 << 20,
		},
		TimelineEvents: env.Int("MD_TIMELINES_MAX_EVENTS_PER_BLOCK", 60),
		ImportRows:     env.Int("MD_TIMELINES_IMPORT_MAX_ROWS", 500),
		BrowseRows:     env.Int("MD_BROWSE_PAGE_SIZE", 30),
		Currency:       currency,
		Probe: catalog.Limits{
			Rows:           min(env.Int("MD_BROWSE_PREVIEW_ROWS", 50), env.Int("MD_PREVIEW_ROWS", 100)),
			SampleRows:     env.Int("MD_BROWSE_PROFILE_SAMPLE", 5000),
			Columns:        env.Int("MD_BROWSE_PROFILE_MAX_COLUMNS", 16),
			WidestTable:    env.Int("MD_BROWSE_PROFILE_SKIP_OVER_COLUMNS", 60),
			Slow:           time.Duration(env.Int("MD_BROWSE_PROFILE_BUDGET_MS", 4000)) * time.Millisecond,
			ProfileAge:     time.Duration(env.Int("MD_BROWSE_PROFILE_TTL", 900)) * time.Second,
			RetryAfter:     time.Duration(env.Int("MD_BROWSE_PROFILE_FAILURE_TTL", 600)) * time.Second,
			ForeignValues:  env.Int("MD_METADATA_FK_MAX_VALUES", 200),
			ForeignTargets: env.Int("MD_METADATA_FK_MAX_TARGETS", 8),
		},
		TrashAge:    days(env, "MD_TRASH_RETENTION_DAYS", 30),
		HistoryAge:  days(env, "MD_QUERY_RUN_RETENTION_DAYS", 90),
		AuditAge:    days(env, "MD_AUDIT_RETENTION_DAYS", 365),
		WebhooksAge: days(env, "MD_WEBHOOK_RETENTION_DAYS", 30),
		TasksAge:    days(env, "MD_TASK_RETENTION_DAYS", 14),
		CallsAge:    days(env, "MD_MCP_LOG_RETENTION_DAYS", 90),
		HistoryDays: max(1, env.Int("MD_QUERY_RUN_MAX_STATS_DAYS", 90)),
		Xray: kit.XrayLimits{
			Cards:         env.Int("MD_XRAY_MAX_WIDGETS", 8),
			Measures:      env.Int("MD_XRAY_MAX_MEASURES", 3),
			TimeSeries:    env.Int("MD_XRAY_MAX_TIME_SERIES", 2),
			Breakdowns:    env.Int("MD_XRAY_MAX_BREAKDOWNS", 3),
			BreakdownRows: env.Int("MD_XRAY_BREAKDOWN_ROWS", 10),
			SampleRows:    env.Int("MD_XRAY_SAMPLE_ROWS", 50),
			Distinct:      int64(env.Int("MD_XRAY_MAX_DIMENSION_CARDINALITY", 50)),
		},
		Lineage: lineage.Limits{
			Objects:  env.Int("MD_LINEAGE_MAX_OBJECTS", 2000),
			Depth:    env.Int("MD_LINEAGE_MAX_DEPTH", 8),
			Nodes:    env.Int("MD_LINEAGE_MAX_NODES", 400),
			Overview: env.Int("MD_LINEAGE_OVERVIEW_NODES", 800),
		},
		Copies: CopySettings{
			Enabled:      env.Bool("MD_MATERIALIZE_ENABLED", true),
			Age:          seconds(env, "MD_MATERIALIZE_MAX_AGE_S", 86400),
			Limits:       copies.Limits{Rows: copyRows(env), Bytes: copyBytes(env)},
			RollupRows:   rollupRows(env),
			Count:        env.Int("MD_MATERIALIZE_MAX_DATASETS", 10),
			Budget:       seconds(env, "MD_MATERIALIZE_BUDGET_S", 300),
			RollupCount:  env.Int("MD_ROLLUP_MAX", 25),
			RollupBudget: seconds(env, "MD_ROLLUP_BUDGET_S", 300),
		},
		Connectors: connectorSettings(env),
		Posts: PostSettings{
			Directory: kept(env, "posts"),
			FileBytes: int64(max(1, env.Int("MD_POST_FILE_MAX_MB", 300))) << 20,
			Space:     int64(max(1, env.Int("MD_POSTS_MAX_MB", 5120))) << 20,
			Late:      time.Duration(max(1, env.Int("MD_POSTS_LATE_MINUTES", 15))) * time.Minute,
		},
		Inspect: InspectSettings{
			Rows:    int64(max(1, env.Int("MD_INSPECT_ROWS", 200_000))),
			Columns: max(1, env.Int("MD_INSPECT_COLUMNS", 40)),
			Time:    time.Duration(max(1, env.Int("MD_INSPECT_SECONDS", 30))) * time.Second,
			Age:     time.Duration(max(0, env.Int("MD_INSPECT_TTL", 86400))) * time.Second,
		},
		Lake: LakeSettings{
			Socket:   env.String("MD_LAKE_SOCKET"),
			Root:     lakeRoot(env),
			Copies:   within(env.Int("MD_LAKE_COPIES", 2), 1, 32),
			PerHome:  max(1, env.Int("MD_LAKE_COPIES_PER_ORG", 2)),
			PartRows: max(1, env.Int("MD_LAKE_PART_ROWS", 1_000_000)),
			Rows:     int64(max(1, env.Int("MD_LAKE_MAX_ROWS", 50_000_000))),
			Time:     time.Duration(max(1, env.Int("MD_LAKE_MAX_MINUTES", 120))) * time.Minute,
			Space:    int64(max(1, env.Int("MD_LAKE_MAX_GB", 20))) << 30,
			Past:     days(env, "MD_LAKE_VERSIONS_DAYS", 30),
		},
		Runner:     env.String("MD_RUNNER_SOCKET"),
		RenderRows: env.Int("MD_RENDER_ROWS", 1000),
		Exports: ExportSettings{
			Directory: kept(env, "files"),
			Rows:      env.Int("MD_EXPORT_MAX_ROWS", 1_000_000),
			Bytes:     int64(env.Int("MD_EXPORT_MAX_MB", 500)) << 20,
			Age:       time.Duration(env.Int("MD_EXPORT_HOURS", 24)) * time.Hour,
			Closed:    int64(env.Int("MD_CLOSED_REPORTS_MAX_MB", 2048)) << 20,
		},
		Paper: PaperSettings{
			Program: env.String("MD_TYPST_PATH", "typst"),
			Limits: paper.Limits{
				Lines: env.Int("MD_PDF_MAX_ROWS", 50_000), Pages: env.Int("MD_PDF_MAX_PAGES", 2000), Bytes: int64(env.Int("MD_PDF_MAX_MB", 100)) << 20,
				Time: min(seconds(env, "MD_PDF_TIMEOUT_S", 300), ExportJob-30*time.Second), Memory: uint64(env.Int("MD_PDF_MEMORY_MB", 1024)) << 20, AtOnce: max(env.Int("MD_PDF_AT_ONCE", 2), 1),
			},
		},
		Converter: strings.TrimRight(env.String("MD_CONVERTER_URL"), "/"),
		Pictures: PictureSettings{
			Directory: kept(env, "pictures"),
			Age:       time.Duration(env.Int("MD_PICTURE_HOURS", 24)) * time.Hour,
		},
		Charts: ChartSettings{
			Path: env.String("MD_CHARTS_PATH"),
			Limits: chart.Limits{
				Points: env.Int("MD_CHART_MAX_POINTS", 10_000), Time: seconds(env, "MD_CHART_TIMEOUT_S", 15), AtOnce: max(env.Int("MD_CHART_AT_ONCE", 2), 1),
			},
		},
		Pivot: block.Limits{
			Rows: env.Int("MD_PIVOT_ROWS", 500), Columns: env.Int("MD_PIVOT_COLS", 200), Cells: env.Int("MD_PIVOT_CELLS", 20000),
		},

		CacheAge:          seconds(env, "MD_CACHE_TTL", 60),
		CacheMaxAge:       seconds(env, "MD_CACHE_MAX_TTL", 3600),
		CacheScheduledAge: seconds(env, "MD_CACHE_SCHEDULED_TTL", 86400),
		Warm: WarmSettings{
			Dashboards: env.Int("MD_CACHE_WARM_MAX_DASHBOARDS", 25),
			Widgets:    env.Int("MD_CACHE_WARM_MAX_WIDGETS", 40),
			Budget:     seconds(env, "MD_CACHE_WARM_BUDGET_S", 120),
		},

		Embed: EmbedSettings{
			Secret: env.String("MD_EMBED_SECRET"), PreviousSecret: env.String("MD_EMBED_PREVIOUS_SECRET"),
			TTL: seconds(env, "MD_EMBED_TTL", 600), MaxTTL: seconds(env, "MD_EMBED_MAX_TTL", 86400),
			Origins: list(env.String("MD_EMBED_ALLOWED_ORIGINS")),
			AI:      env.Bool("MD_AI_EMBED_ENABLED", true),
		},
		Usage: UsageSettings{
			Enabled: env.Bool("MD_USAGE_ENABLED", true),
			Renders: decimal(env, "MD_USAGE_SAMPLE_RENDERS", 1),
			Window:  seconds(env, "MD_USAGE_VIEW_DEDUPE_S", 60),
			Age:     days(env, "MD_USAGE_RETENTION_DAYS", 90),
		},

		Notify: notify.Settings{
			Recipients:    env.Int("MD_MAIL_MAX_RECIPIENTS", 20),
			Rows:          env.Int("MD_MAIL_MAX_ROWS", 20),
			FileRows:      env.Int("MD_MAIL_ATTACHMENT_ROWS", 5000),
			FileBytes:     env.Int("MD_MAIL_MAX_ATTACHMENT_KB", 5120) << 10,
			HeadlineCount: 6,
			Attempts:      env.Int("MD_NOTIFY_ATTEMPTS", 3),
			Backoff:       time.Duration(env.Int("MD_NOTIFY_BACKOFF_MS", 500)) * time.Millisecond,
			Timeout:       seconds(env, "MD_NOTIFY_TIMEOUT", 10),
		},
		Channels: env.Int("MD_NOTIFY_MAX_CHANNELS", 10),
		Widgets:  env.Int("MD_MAIL_MAX_WIDGETS", 12),

		WhatsAppDaily: env.Int("MD_WHATSAPP_DAILY", 200),
		Insight: InsightSettings{
			Limits: insight.Limits{
				Change:    decimal(env, "MD_AI_DIGEST_POP_THRESHOLD", 0.25),
				Deviation: decimal(env, "MD_AI_DIGEST_Z_THRESHOLD", 3.5),
				History:   env.Int("MD_AI_DIGEST_MIN_POINTS", 6),
				Findings:  env.Int("MD_AI_DIGEST_MAX_FINDINGS", 8),
			},
			Budget: insight.Budget{
				Questions: env.Int("MD_AI_DIGEST_MAX_DRILLS", 4),
				Time:      seconds(env, "MD_AI_DIGEST_DRILL_BUDGET", 20),
			},
		},

		AI: AISettings{
			Provider: env.String("MD_AI_PROVIDER", llm.OpenRouter),
			Model:    env.String("MD_AI_MODEL", "minimax/minimax-m2"),
			Timeout:  seconds(env, "MD_AI_TIMEOUT", 120),
			Steps:    max(1, env.Int("MD_AI_MAX_STEPS", 16)),
			Tokens:   int64(env.Int("MD_AI_MAX_TOKENS", 1_000_000)),
			Answer:   env.Int("MD_AI_MAX_OUTPUT_TOKENS", 16_384),
			Turn:     seconds(env, "MD_AI_TURN_TIMEOUT", 600),
			Slack:    strings.TrimRight(env.String("SLACK_URL", "https://slack.com/api"), "/"),
			Studies: StudySettings{
				Queries: max(1, env.Int("MD_AI_STUDY_MAX_QUERIES", 40)),
				Tokens:  int64(max(1, env.Int("MD_AI_STUDY_MAX_TOKENS", 600_000))),
				Time:    min(seconds(env, "MD_AI_STUDY_TIMEOUT", 600), StudyJob-time.Minute),
			},
			Visitors: VisitorSettings{
				Steps:         max(1, env.Int("MD_AI_EMBED_MAX_STEPS", 6)),
				Timeout:       seconds(env, "MD_AI_EMBED_TIMEOUT", 45),
				Question:      max(20, env.Int("MD_AI_EMBED_MAX_QUESTION", 500)),
				PerCredential: env.Int("MD_AI_EMBED_PER_CREDENTIAL", 5),
				PerHome:       env.Int("MD_AI_EMBED_PER_ORG", 60),
				Monthly:       int64(env.Int("MD_AI_EMBED_MONTHLY", 1000)),
				Series:        max(1, env.Int("MD_AI_EMBED_MAX_SERIES", 6)),
				Points:        max(1, env.Int("MD_AI_EMBED_MAX_POINTS", 60)),
				Rows:          max(1, env.Int("MD_AI_EMBED_MAX_ROWS", 40)),
			},
			Digests:       env.Bool("MD_AI_DIGEST_ENABLED", true),
			DigestTimeout: seconds(env, "MD_AI_DIGEST_TIMEOUT", 60),
		},
	}
}

func copyRows(env *config.Env) int   { return env.Int("MD_MATERIALIZE_MAX_ROWS", 100_000) }
func copyBytes(env *config.Env) int  { return env.Int("MD_MATERIALIZE_MAX_KB", 51200) << 10 }
func rollupRows(env *config.Env) int { return env.Int("MD_ROLLUP_MAX_ROWS", 200_000) }

func lakeRoot(env *config.Env) string { return env.String("MD_LAKE_ROOT", "/data/lake") }

func decimal(env *config.Env, name string, otherwise float64) float64 {
	return env.Value(name, otherwise, func(text string) (float64, error) { return strconv.ParseFloat(text, 64) })
}

func list(text string) []string {
	return strings.FieldsFunc(text, func(r rune) bool { return r == ',' || r == ' ' })
}

// days are at least one: what is kept for no time at all would be lost by a mistake.
func days(env *config.Env, name string, otherwise int) time.Duration {
	return time.Duration(max(1, env.Int(name, otherwise))) * 24 * time.Hour
}

func seconds(env *config.Env, name string, otherwise int) time.Duration {
	return time.Duration(env.Int(name, otherwise)) * time.Second
}

func oidcSettings(env *config.Env, address string) oidc.Settings {
	return oidc.Settings{
		Issuer:       strings.TrimSpace(env.String("MD_OIDC_ISSUER")),
		ClientID:     strings.TrimSpace(env.String("MD_OIDC_CLIENT_ID")),
		ClientSecret: strings.TrimSpace(env.String("MD_OIDC_CLIENT_SECRET")),
		Scopes:       strings.Fields(env.String("MD_OIDC_SCOPES", "openid email profile")),
		Attributes:   env.String("MD_OIDC_ATTRIBUTES"),
		Callback:     address + "/api/v1/auth/oidc/callback",
		DiscoveryAge: time.Duration(env.Int("MD_OIDC_DISCOVERY_TTL", 3600)) * time.Second,
		Timeout:      time.Duration(env.Int("MD_OIDC_HTTP_TIMEOUT", 10)) * time.Second,
	}
}

func captchaSettings(env *config.Env) captcha.Settings {
	return captcha.Settings{
		Provider: strings.ToLower(strings.TrimSpace(env.String("MD_CAPTCHA_PROVIDER"))),
		SiteKey:  strings.TrimSpace(env.String("MD_CAPTCHA_SITE_KEY")),
		Secret:   strings.TrimSpace(env.String("MD_CAPTCHA_SECRET")),
	}
}

func ldapSettings(env *config.Env) ldap.Settings {
	return ldap.Settings{
		URL:            strings.TrimSpace(env.String("MD_LDAP_URL")),
		StartTLS:       env.Bool("MD_LDAP_STARTTLS", false),
		AllowPlaintext: env.Bool("MD_LDAP_ALLOW_PLAINTEXT", false),
		CAFile:         env.String("MD_LDAP_CA_FILE"),
		Timeout:        time.Duration(within(env.Int("MD_LDAP_TIMEOUT", 5), 1, 60)) * time.Second,
		BindDN:         env.String("MD_LDAP_BIND_DN"),
		BindPassword:   env.String("MD_LDAP_BIND_PASSWORD"),
		BaseDN:         env.String("MD_LDAP_BASE_DN"),
		UserFilter:     env.String("MD_LDAP_USER_FILTER", "(&(objectClass=person)(mail={login}))"),
		Email:          env.String("MD_LDAP_EMAIL_ATTRIBUTE", "mail"),
		Name:           env.String("MD_LDAP_NAME_ATTRIBUTE", "displayName"),
		Groups:         env.String("MD_LDAP_GROUP_ATTRIBUTE", "memberOf"),
		Attributes:     env.String("MD_LDAP_ATTRIBUTES"),
		GroupBaseDN:    env.String("MD_LDAP_GROUP_BASE_DN"),
		GroupFilter:    env.String("MD_LDAP_GROUP_FILTER", "(|(member={dn})(uniqueMember={dn}))"),
		Organization:   strings.TrimSpace(env.String("MD_LDAP_ORGANIZATION")),
		Roles:          env.String("MD_LDAP_GROUP_ROLES"),
		DefaultRole:    models.Role(strings.TrimSpace(env.String("MD_LDAP_DEFAULT_ROLE"))),
	}
}

// Problem is what is wrong in the settings about who signs in, which should not wait for
// somebody to try.
func Problem(env *config.Env) error {
	return errors.Join(captchaSettings(env).Problem(), ldapSettings(env).Problem(), oidcSettings(env, "").Problem())
}

func sourceSettings(env *config.Env, database config.Database) sources.Settings {
	settings := sources.Settings{
		Connect:            time.Duration(env.Int("MD_CONNECT_TIMEOUT_MS", 5000)) * time.Millisecond,
		Tunnel:             time.Duration(env.Int("MD_SSH_READY_TIMEOUT_S", 10)) * time.Second,
		Statement:          time.Duration(env.Int("MD_STATEMENT_TIMEOUT_MS", 15000)) * time.Millisecond,
		Size:               transport.Size{Answer: max(64<<20, copyBytes(env)), Value: 8 << 20, Columns: widest},
		CellBytes:          env.Int("MD_CELL_BYTES", 4096),
		SchemaAge:          time.Duration(env.Int("MD_SCHEMA_TTL_HOURS", 24)) * time.Hour,
		ExposeDriverErrors: env.Bool("MD_EXPOSE_DRIVER_ERRORS", true),
		AllowSQLite:        env.Bool("MD_ALLOW_SQLITE", true),
		SQLiteRoot:         env.String("MD_SQLITE_ROOT"),
		Uploads:            kept(env, "uploads"),
		BlockPrivate:       env.Bool("MD_BLOCK_PRIVATE_NETWORKS", false),
		IdentityHosts:      list(strings.ToLower(env.String("MD_CLOUD_IDENTITY_HOSTS"))),
		Environment:        func(name string) string { return env.String(name) },
		BigQueryMaxBytes:   int64(env.Int("MD_BIGQUERY_MAX_BYTES_BILLED", 20<<30)),
		Own:                own(database),
		Copies:             kept(env, "copies"),
		Lake:               lakeRoot(env),
		LakeSocket:         env.String("MD_LAKE_SOCKET"),
		CopyRows:           max(copyRows(env), rollupRows(env)),
		Documents:          env.Int("MD_MONGODB_MAX_DOCUMENTS", 200_000),
		Export:             min(seconds(env, "MD_EXPORT_TIMEOUT_S", 540), ExportJob-30*time.Second),
	}
	if env.Bool("MD_DEMO_MODE", false) {
		// Anybody can type SQL there.
		settings.Statement = min(settings.Statement, 3*time.Second)
		settings.Size = transport.Size{Answer: 8 << 20, Value: 256 << 10, Columns: 100}
	}

	return settings
}

// ExportSettings are about the files with all the rows of a table.
type ExportSettings struct {
	Directory string
	Rows      int           // MD_EXPORT_MAX_ROWS
	Bytes     int64         // MD_EXPORT_MAX_MB
	Age       time.Duration // MD_EXPORT_HOURS, for how long a file is there
	Closed    int64         // MD_CLOSED_REPORTS_MAX_MB, of all the closed reports of an organization
}

// PictureSettings are about the charts that Slack brings from here.
type PictureSettings struct {
	Directory string
	Age       time.Duration // MD_PICTURE_HOURS
}

// PaperSettings are about the documents that people print.
type PaperSettings struct {
	Program string // MD_TYPST_PATH
	Limits  paper.Limits
}

// ChartSettings are about the charts that the server draws, for files and messages.
type ChartSettings struct {
	Path   string // MD_CHARTS_PATH, empty for the one beside the studio
	Limits chart.Limits
}

// StudyJob is how long the queue gives to a study.
const StudyJob = 30 * time.Minute

// ExportJob is how long making a file may take. The query of one stops before.
const ExportJob = 10 * time.Minute

// widest is how many columns an answer of SQLite may have, so no table that the product makes
// has more.
const widest = 500

func within(value, least, most int) int { return max(least, min(most, value)) }

// kept is where the product puts its own files. It is a whole path: what is stored has to be
// found from any directory.
func kept(env *config.Env, what string) string {
	path := filepath.Join(cmp.Or(env.String("MD_SQLITE_ROOT"), "storage/app/mad-dash"), what)
	if whole, err := filepath.Abs(path); err == nil {
		return whole
	}

	return path
}

// own is where the product keeps its data.
func own(database config.Database) []network.Source {
	address := database.URL
	if database.Default != "" {
		address = database.Connections[database.Default].URL
	}
	if path, ok := strings.CutPrefix(address, "sqlite:"); ok {
		path, _, _ = strings.Cut(path, "?")

		return []network.Source{{Engine: "sqlite", Database: strings.TrimPrefix(path, "//")}}
	}
	server, err := url.Parse(address)
	if err != nil || address == "" {
		return nil
	}

	return []network.Source{{Engine: "pgsql", Host: server.Hostname(), Database: strings.Trim(server.Path, "/")}}
}

func connectorSettings(env *config.Env) ConnectorSettings {
	app := func(id, secret string) *connector.App {
		return &connector.App{ClientID: strings.TrimSpace(env.String(id)), ClientSecret: strings.TrimSpace(env.String(secret)), Fields: map[string]string{}}
	}

	microsoft := app("MD_CONNECTOR_MICROSOFT_ADS_CLIENT_ID", "MD_CONNECTOR_MICROSOFT_ADS_CLIENT_SECRET")
	microsoft.Fields["developerToken"] = strings.TrimSpace(env.String("MD_CONNECTOR_MICROSOFT_ADS_DEVELOPER_TOKEN"))

	return ConnectorSettings{
		Apps: map[string]*connector.App{
			"google":         app("MD_CONNECTOR_GOOGLE_CLIENT_ID", "MD_CONNECTOR_GOOGLE_CLIENT_SECRET"),
			"meta":           app("MD_CONNECTOR_META_CLIENT_ID", "MD_CONNECTOR_META_CLIENT_SECRET"),
			"linkedin":       app("MD_CONNECTOR_LINKEDIN_CLIENT_ID", "MD_CONNECTOR_LINKEDIN_CLIENT_SECRET"),
			"linkedin_pages": app("MD_CONNECTOR_LINKEDIN_PAGES_CLIENT_ID", "MD_CONNECTOR_LINKEDIN_PAGES_CLIENT_SECRET"),
			"microsoft_ads":  microsoft,
			"spotify":        app("MD_CONNECTOR_SPOTIFY_CLIENT_ID", "MD_CONNECTOR_SPOTIFY_CLIENT_SECRET"),
			"pinterest":      app("MD_CONNECTOR_PINTEREST_CLIENT_ID", "MD_CONNECTOR_PINTEREST_CLIENT_SECRET"),
			"threads":        app("MD_CONNECTOR_THREADS_CLIENT_ID", "MD_CONNECTOR_THREADS_CLIENT_SECRET"),
			"tiktok":         app("MD_CONNECTOR_TIKTOK_CLIENT_ID", "MD_CONNECTOR_TIKTOK_CLIENT_SECRET"),
			"tiktok_ads":     app("MD_CONNECTOR_TIKTOK_ADS_CLIENT_ID", "MD_CONNECTOR_TIKTOK_ADS_CLIENT_SECRET"),
			"x":              app("MD_CONNECTOR_X_CLIENT_ID", "MD_CONNECTOR_X_CLIENT_SECRET"),
			"cardapio_web":   app("MD_CONNECTOR_CARDAPIO_WEB_CLIENT_ID", ""),
			"nuvemshop":      app("MD_CONNECTOR_NUVEMSHOP_CLIENT_ID", "MD_CONNECTOR_NUVEMSHOP_CLIENT_SECRET"),
			"olist":          app("MD_CONNECTOR_OLIST_CLIENT_ID", "MD_CONNECTOR_OLIST_CLIENT_SECRET"),
			"rd_marketing":   app("MD_CONNECTOR_RD_MARKETING_CLIENT_ID", "MD_CONNECTOR_RD_MARKETING_CLIENT_SECRET"),
			"rd_crm":         app("MD_CONNECTOR_RD_CRM_CLIENT_ID", "MD_CONNECTOR_RD_CRM_CLIENT_SECRET"),

			// The ones that publish are registered apart, so that the ones above only read.
			"meta_posts":       app("MD_POSTS_META_CLIENT_ID", "MD_POSTS_META_CLIENT_SECRET"),
			"meta_ads_changes": app("MD_ADS_META_CLIENT_ID", "MD_ADS_META_CLIENT_SECRET"),
			"threads_posts":    app("MD_POSTS_THREADS_CLIENT_ID", "MD_POSTS_THREADS_CLIENT_SECRET"),
			"tiktok_posts":     app("MD_POSTS_TIKTOK_CLIENT_ID", "MD_POSTS_TIKTOK_CLIENT_SECRET"),
			"linkedin_posts":   app("MD_POSTS_LINKEDIN_CLIENT_ID", "MD_POSTS_LINKEDIN_CLIENT_SECRET"),
			"google_posts":     app("MD_POSTS_GOOGLE_CLIENT_ID", "MD_POSTS_GOOGLE_CLIENT_SECRET"),
			"pinterest_posts":  app("MD_POSTS_PINTEREST_CLIENT_ID", "MD_POSTS_PINTEREST_CLIENT_SECRET"),
			"google_drive":     app("MD_POSTS_GOOGLE_DRIVE_CLIENT_ID", "MD_POSTS_GOOGLE_DRIVE_CLIENT_SECRET"),
			"canva":            app("MD_POSTS_CANVA_CLIENT_ID", "MD_POSTS_CANVA_CLIENT_SECRET"),
		},
		AtOnce: max(1, env.Int("MD_CONNECTORS_AT_ONCE", 3)),
		Space:  int64(max(1, env.Int("MD_CONNECTORS_MAX_MB", 2048))) << 20,
	}
}
