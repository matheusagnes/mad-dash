package seeders

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"math/rand/v2"
	"strings"
	"time"

	"go.laravel.com/date"
)

const history = 48 // months, with the current one, which is not over

type segment struct {
	name, plan     string
	share          int
	invoice, seats [2]int // of a new account, the invoice in dollars a month
	churn          int    // of a hundred accounts
	negotiation    [2]int // months
}

type region struct {
	name  string
	share int
}

type severity struct {
	name            string
	share           int
	response, hours [2]int // the response in minutes
	promised        int    // minutes
}

var (
	segments = []segment{
		{"SMB", "Starter", 63, [2]int{290, 710}, [2]int{3, 25}, 17, [2]int{0, 2}},
		{"Mid-Market", "Growth", 29, [2]int{1380, 3960}, [2]int{20, 140}, 9, [2]int{2, 4}},
		{"Enterprise", "Enterprise", 8, [2]int{5280, 17400}, [2]int{120, 1400}, 4, [2]int{3, 7}},
	}
	severities = []severity{
		{"S1 — Critical", 6, [2]int{4, 22}, [2]int{1, 9}, 15},
		{"S2 — High", 19, [2]int{12, 70}, [2]int{4, 26}, 60},
		{"S3 — Medium", 45, [2]int{30, 190}, [2]int{8, 72}, 180},
		{"S4 — Low", 30, [2]int{60, 380}, [2]int{16, 160}, 480},
	}
	regions = []region{{"Brazil", 46}, {"LatAm", 17}, {"North America", 24}, {"Europe", 13}}

	industries = []string{"Retail", "Financial services", "Healthcare", "Manufacturing", "Technology", "Education", "Logistics", "Telecom"}
	sellers    = []string{"Beatriz Nogueira", "Caio Ferraz", "Daniela Prado", "Eduardo Lins", "Fernanda Arruda", "Gustavo Rocha", "Helena Vasques", "Igor Mendonça"}
	managers   = []string{"Aline Castro", "Bruno Tavares", "Clara Ribeiro", "Diego Assunção", "Elisa Marques"}
	reasons    = []string{"Price", "Low adoption", "Switched vendor", "Merger or acquisition", "Project ended", "Missing feature"}
	stages     = []string{"Qualification", "Discovery", "Proposal", "Negotiation"}

	companies = [3][]string{
		{
			"Norte", "Vértice", "Atlas", "Meridian", "Aurora", "Cordilheira", "Praia", "Boreal", "Lumen", "Solaris", "Ápice", "Terrano",
			"Vega", "Ônix", "Palmares", "Ibirá", "Cristal", "Ferrovia", "Delta", "Sirius", "Marlim", "Guará", "Zênite", "Pampa",
		},
		{
			"Logistics", "Bank", "Health", "Tech", "Retail", "Energy", "Capital", "Foods", "Pharma", "Insurance", "Telecom", "Learning",
			"Industries", "Mobility",
		},
		{"Inc.", "Ltd", "Group", "Holdings", "Global", "Partners"},
	}
)

// books are the ones of a company that sells software by subscription.
type books struct {
	context.Context
	tx       *sql.Tx
	random   *rand.Rand
	first    time.Time // the first month
	inserts  map[string]*sql.Stmt
	accounts []account
	active   [history][]int // the accounts of each month
}

type account struct {
	id         int
	segment    *segment
	region     string
	seller     string
	seats      int
	start, end int     // the months it paid for, without the last
	invoice    float64 // the first one
}

// acme fills the warehouse of a company. Everything but the dates is the same every time.
func acme(ctx context.Context, tx *sql.Tx) error {
	today := date.Now(ctx).UTC()
	b := &books{
		Context: ctx, tx: tx, random: rand.New(rand.NewPCG(48, 48)), inserts: map[string]*sql.Stmt{},
		first: time.Date(today.Year(), today.Month()-history+1, 1, 0, 0, 0, 0, time.UTC),
	}
	for _, statement := range []string{
		`CREATE TABLE accounts (id INTEGER PRIMARY KEY, name TEXT NOT NULL, segment TEXT NOT NULL, industry TEXT NOT NULL,
			region TEXT NOT NULL, plan TEXT NOT NULL, account_exec TEXT NOT NULL, csm TEXT NOT NULL, seats INTEGER NOT NULL,
			health_score INTEGER NOT NULL, started_month TEXT NOT NULL, churned_month TEXT, churn_reason TEXT)`,
		`CREATE TABLE subscription_months (id INTEGER PRIMARY KEY, account_id INTEGER NOT NULL REFERENCES accounts(id),
			month TEXT NOT NULL, month_date TEXT NOT NULL, month_index INTEGER NOT NULL, mrr REAL NOT NULL, arr REAL NOT NULL,
			seats INTEGER NOT NULL, plan TEXT NOT NULL, tenure_months INTEGER NOT NULL)`,
		`CREATE TABLE arr_movements (id INTEGER PRIMARY KEY, account_id INTEGER NOT NULL REFERENCES accounts(id),
			month TEXT NOT NULL, month_index INTEGER NOT NULL, kind TEXT NOT NULL, mrr_delta REAL NOT NULL, arr_delta REAL NOT NULL)`,
		`CREATE TABLE opportunities (id INTEGER PRIMARY KEY, account_id INTEGER REFERENCES accounts(id), name TEXT NOT NULL,
			segment TEXT NOT NULL, region TEXT NOT NULL, account_exec TEXT NOT NULL, stage TEXT NOT NULL, amount REAL NOT NULL,
			created_month TEXT NOT NULL, close_month TEXT)`,
		`CREATE TABLE tickets (id INTEGER PRIMARY KEY, account_id INTEGER NOT NULL REFERENCES accounts(id), severity TEXT NOT NULL,
			opened_month TEXT NOT NULL, first_response_minutes INTEGER NOT NULL, resolution_hours REAL NOT NULL,
			breached_sla INTEGER NOT NULL, csat INTEGER)`,
	} {
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			return err
		}
	}
	for _, write := range []func() error{b.sign, b.bill, b.negotiate, b.support} {
		if err := write(); err != nil {
			return err
		}
	}
	for _, index := range []string{
		"subscription_months (month)", "subscription_months (account_id, month_index)", "arr_movements (month, kind)",
		"opportunities (close_month, stage)", "tickets (opened_month, severity)",
	} {
		name := strings.Trim(strings.NewReplacer(" (", "_", ", ", "_", ")", "").Replace(index), "_")
		if _, err := tx.ExecContext(ctx, "CREATE INDEX by_"+name+" ON "+index); err != nil {
			return err
		}
	}

	return nil
}

// sign makes the accounts. More come each month, so that the cohorts are not all alike.
func (b *books) sign() error {
	used := map[string]bool{}
	for month := range history {
		for range 18 + 26*month/(history-1) + b.between(-4, 4) {
			a := account{id: len(b.accounts) + 1, start: month, end: history, seller: b.one(sellers)}
			a.segment = weighted(b.random, segments, func(s segment) int { return s.share })
			a.region = weighted(b.random, regions, func(r region) int { return r.share }).name
			name := ""
			for name == "" || used[name] {
				name = b.one(companies[0]) + " " + b.one(companies[1]) + " " + b.one(companies[2])
			}
			if a.id == 1 {
				// The customer portal opens with this one, so it is there and it stays.
				name, a.segment = "Aurora Health Group", &segments[2]
			}
			used[name] = true
			a.seats, a.invoice = b.within(a.segment.seats), float64(b.within(a.segment.invoice))
			health := b.between(58, 98)
			var churned, reason any
			if left := history - month; left > 3 && a.id > 1 && b.random.IntN(100) < a.segment.churn {
				a.end = month + 3 + b.random.IntN(left-3)
				health, churned, reason = b.between(18, 58), b.month(a.end), b.one(reasons)
			}
			b.accounts = append(b.accounts, a)
			if err := b.add("accounts", name, a.segment.name, b.one(industries), a.region, a.segment.plan, a.seller, b.one(managers),
				a.seats, health, b.month(month), churned, reason); err != nil {
				return err
			}
		}
	}

	return nil
}

// bill writes what each account pays in each month, and next to it what changed: the
// movements of a month always add up to the difference between two balances.
func (b *books) bill() error {
	for _, a := range b.accounts {
		invoice, before := a.invoice, 0.0
		move := func(month int, kind string, by float64) error {
			return b.add("arr_movements", a.id, b.month(month), month, kind, cents(by), cents(by*12))
		}
		for month := a.start; month < a.end; month++ {
			tenure, kind := month-a.start, "new"
			if tenure > 0 {
				grows := 1.0
				switch luck := b.random.IntN(100); {
				case luck < 16:
					grows = 1 + float64(b.between(4, 18))/100
				case luck < 20:
					grows = 1 - float64(b.between(3, 10))/100
				}
				a.seats = max(1, int(math.Round(float64(a.seats)*grows)))
				if tenure%12 == 0 {
					grows *= 1.05 // the price of the contract that is renewed
				}
				if invoice, kind = cents(invoice*grows), "expansion"; invoice < before {
					kind = "contraction"
				}
			}
			if invoice != before {
				if err := move(month, kind, invoice-before); err != nil {
					return err
				}
			}
			if err := b.add("subscription_months", a.id, b.month(month), b.month(month)+"-01", month, invoice, cents(invoice*12), a.seats,
				a.segment.plan, tenure); err != nil {
				return err
			}
			b.active[month] = append(b.active[month], a.id)
			before = invoice
		}
		if a.end < history {
			if err := move(a.end, "churn", -before); err != nil {
				return err
			}
		}
	}

	return nil
}

// negotiate writes the sales: one won for each account, about two and a half lost for each,
// and the ones that are open now.
func (b *books) negotiate() error {
	for _, a := range b.accounts {
		opened := max(0, a.start-b.within(a.segment.negotiation))
		if err := b.add("opportunities", a.id, "Annual contract — "+a.segment.name, a.segment.name, a.region, a.seller, "Closed won",
			cents(a.invoice*12), b.month(opened), b.month(a.start)); err != nil {
			return err
		}
	}
	like := func(stage string, size float64, opened int, closed any) error {
		a := b.accounts[b.random.IntN(len(b.accounts))]

		return b.add("opportunities", nil, "Opportunity — "+a.segment.name, a.segment.name, a.region, b.one(sellers), stage,
			cents(a.invoice*12*size), b.month(opened), closed)
	}
	for range len(b.accounts) * 13 / 5 {
		opened := b.random.IntN(history - 1)
		closed := min(history-1, opened+b.between(1, 6))
		if err := like("Closed lost", float64(b.between(70, 160))/100, opened, b.month(closed)); err != nil {
			return err
		}
	}
	for range 780 {
		stage := b.random.IntN(len(stages)) // a later one is older and larger
		size := (1 + 0.22*float64(stage)) * float64(b.between(90, 260)) / 100
		if err := like(stages[stage], size, history-1-b.between(0, 2+2*stage), nil); err != nil {
			return err
		}
	}

	return nil
}

// support writes the tickets, which follow the number of accounts. The answers get a quarter
// faster along the years.
func (b *books) support() error {
	for month, active := range b.active {
		faster := 1 - 0.25*float64(month)/(history-1)
		for range len(active) * 9 / 10 {
			s := weighted(b.random, severities, func(s severity) int { return s.share })
			response := int(math.Round(float64(b.within(s.response)) * faster))
			hours := math.Round((float64(b.within(s.hours))+b.random.Float64())*faster*10) / 10
			late := 0
			if response > s.promised {
				late = 1
			}
			var score any
			if b.random.IntN(100) < 62 {
				score = 5 - late - max(0, b.random.IntN(10)-6)
			}
			if err := b.add("tickets", active[b.random.IntN(len(active))], s.name, b.month(month), response, hours, late, score); err != nil {
				return err
			}
		}
	}

	return nil
}

// add writes a row after the last one.
func (b *books) add(table string, values ...any) error {
	insert, ok := b.inserts[table]
	if !ok {
		var err error
		insert, err = b.tx.PrepareContext(b, fmt.Sprintf("INSERT INTO %s VALUES (NULL%s)", table, strings.Repeat(", ?", len(values))))
		if err != nil {
			return err
		}
		b.inserts[table] = insert
	}
	_, err := insert.ExecContext(b, values...)

	return err
}

func (b *books) month(n int) string { return b.first.AddDate(0, n, 0).Format("2006-01") }

func (b *books) between(least, most int) int { return least + b.random.IntN(most-least+1) }

func (b *books) within(limits [2]int) int { return b.between(limits[0], limits[1]) }

func (b *books) one(of []string) string { return of[b.random.IntN(len(of))] }

// weighted chooses one, by the share that each has of a hundred.
func weighted[T any](random *rand.Rand, all []T, share func(T) int) *T {
	luck := random.IntN(100)
	for i := range all {
		if luck -= share(all[i]); luck < 0 {
			return &all[i]
		}
	}

	return &all[len(all)-1]
}

func cents(value float64) float64 { return math.Round(value*100) / 100 }
