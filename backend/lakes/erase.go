package lakes

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"go.laravel.com/crypt"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/workflow"

	"app/api"
	"app/audit"
	"app/engine/lake"
	"app/models"
	"app/services"
	"app/tenant"
)

// farewell is how long the files of the versions from before wait for the queries that read them.
var farewell = 30 * time.Second

// Place is a column where a person was found.
type Place struct {
	TableULID string `json:"tableUlid"`
	Table     string `json:"table"`
	Column    string `json:"column"`
	Rows      int64  `json:"rows"`
	// Sure is for a column that says who somebody is. In another one the same value may be anything.
	Sure bool `json:"sure"`
}

// Mention is a text that has a value inside of it. Nothing erases it by itself.
type Mention struct {
	Table  string `json:"table"`
	Column string `json:"column"`
	Rows   int64  `json:"rows"`
}

type Trace struct {
	Places   []Place   `json:"places"`
	Mentions []Mention `json:"mentions"`
}

// spellings are the ways that a database may have written a value: a document comes with its dots
// or without them.
func spellings(value string) []string {
	value = strings.ToLower(strings.TrimSpace(value))
	found := []string{value}
	digits := strings.Map(func(r rune) rune {
		switch {
		case r >= '0' && r <= '9':
			return r
		case strings.ContainsRune(" .-/()+", r):
			return -1
		}

		return '?'
	}, value)
	if len(digits) < 8 || strings.Contains(digits, "?") {
		return found
	}
	found = append(found, digits)
	switch len(digits) {
	case 11:
		found = append(found, digits[:3]+"."+digits[3:6]+"."+digits[6:9]+"-"+digits[9:])
	case 14:
		found = append(found, digits[:2]+"."+digits[2:5]+"."+digits[5:8]+"/"+digits[8:12]+"-"+digits[12:])
	}
	slices.Sort(found)

	return slices.Compact(found)
}

// tells is false for a column that never says who somebody is by itself: an amount, a date or
// what was masked.
func tells(kind string, column *lake.Column) bool {
	if column != nil && column.Treatment == lake.Mask {
		return false
	}

	return kind == lake.Text || kind == lake.Integer || kind == lake.Bigint || strings.HasSuffix(kind, ",0)")
}

// signsIn are the ways to ask the engine for the values in a column.
func signsIn(hide *lake.Hider, table *models.LakeTable, field lake.Field, values []string) []lake.Sign {
	var signs []lake.Sign
	for _, value := range values {
		signs = append(signs, lake.Sign{Table: table.Name, Column: field.Name, Value: value})
		if field.Type == lake.Text {
			for _, code := range hide.Codes(value) {
				signs = append(signs, lake.Sign{Table: table.Name, Column: field.Name, Value: code})
			}
		}
	}

	return signs
}

func columnOf(table *models.LakeTable, name string) *lake.Column {
	i := slices.IndexFunc(table.Columns.V, func(column lake.Column) bool { return column.Name == name })
	if i < 0 {
		return nil
	}

	return &table.Columns.V[i]
}

func published(ctx context.Context) ([]models.LakeTable, error) {
	return tenant.Query[models.LakeTable](ctx).WhereNotNull("published_at").WhereNotNull("fields").OrderBy("label").Get(ctx)
}

func all(values []string) []string {
	var every []string
	for _, value := range values {
		every = append(every, spellings(value)...)
	}
	slices.Sort(every)

	return slices.Compact(every)
}

// readable refuses to look for a person where the codes are the ones of a key that is not here: not
// finding them would not say that they are not there.
func readable(hide *lake.Hider, tables []models.LakeTable) error {
	for i := range tables {
		if with := tables[i].CodedWith; hasCodes(&tables[i]) && with != nil && !knows(hide, []string{*with}) {
			return api.Fail(http.StatusConflict, api.LakeKeyUnknown,
				fmt.Sprintf("The codes of %q were made with an APP_KEY that is not here. Copy the table again, or give the key back in APP_PREVIOUS_KEYS.", tables[i].Label),
				map[string]string{"table": tables[i].Label})
		}
	}

	return nil
}

// Search tells where somebody is, in every table of the lake.
func Search(ctx context.Context, values []string) (*Trace, error) {
	engine, err := Must(ctx)
	if err != nil {
		return nil, err
	}
	tables, err := published(ctx)
	if err != nil {
		return nil, err
	}
	hide, every, trace := hider(ctx), all(values), &Trace{Places: []Place{}, Mentions: []Mention{}}
	if err := readable(hide, tables); err != nil {
		return nil, err
	}
	var signs []lake.Sign
	var of []int // the place of each sign
	labels := map[string]string{}
	for i := range tables {
		table := &tables[i]
		labels[table.Name] = table.Label
		for _, field := range table.Fields.V {
			column := columnOf(table, field.Name)
			if !tells(field.Type, column) {
				continue
			}
			for _, sign := range signsIn(hide, table, field, every) {
				signs, of = append(signs, sign), append(of, len(trace.Places))
			}
			trace.Places = append(trace.Places, Place{
				TableULID: table.ULID, Table: table.Label, Column: field.Name, Sure: field.Open != "" || column != nil && column.Personal != "",
			})
		}
	}
	if len(signs) == 0 {
		return trace, nil
	}
	found, err := engine.Look(ctx, tenant.Organization(ctx).ULID, signs)
	if err != nil {
		return nil, unavailable(ctx, err)
	}
	for i, rows := range found.Rows {
		trace.Places[of[i]].Rows += rows
	}
	trace.Places = slices.DeleteFunc(trace.Places, func(place Place) bool { return place.Rows == 0 })
	for _, one := range found.Mentions {
		if label, ok := labels[one.Table]; ok {
			trace.Mentions = append(trace.Mentions, Mention{Table: label, Column: one.Column, Rows: one.Rows})
		}
	}

	return trace, nil
}

func unavailable(ctx context.Context, err error) error {
	failure, ok := errors.AsType[*lake.Failure](err)
	if !ok {
		return err
	}
	slog.WarnContext(ctx, "The lake did not look for a person.", "code", failure.Code, "message", failure.Message)

	return api.Fail(http.StatusServiceUnavailable, api.LakeEngineOff, "The engine of the lake did not answer. Try again in a moment.")
}

// Chosen is a column that says who the person is.
type Chosen struct {
	Table  string `json:"tableUlid"`
	Column string `json:"column"`
}

// Erase takes somebody out of the tables that were chosen, in all their versions, and does not let
// the next copies bring them back.
func Erase(ctx context.Context, values []string, chosen []Chosen) (*models.LakeErasure, error) {
	if _, err := Must(ctx); err != nil {
		return nil, err
	}
	tables, err := published(ctx)
	if err != nil {
		return nil, err
	}
	hide, every := hider(ctx), all(values)
	if err := readable(hide, tables); err != nil {
		return nil, err
	}
	// With every key: a backup from before may have the codes of another one.
	var codes []string
	for _, value := range every {
		codes = append(codes, hide.Codes(value)...)
	}
	_, sources, err := Around(ctx, tables)
	if err != nil {
		return nil, err
	}
	var signs []models.LakeSign
	for _, one := range chosen {
		i := slices.IndexFunc(tables, func(table models.LakeTable) bool { return table.ULID == one.Table })
		if i < 0 || !slices.ContainsFunc(tables[i].Fields.V, func(field lake.Field) bool {
			return field.Name == one.Column && tells(field.Type, columnOf(&tables[i], field.Name))
		}) {
			return nil, refused("places", "One of these columns does not say who somebody is.")
		}
		signs = append(signs, models.LakeSign{
			SourceULID: sources[tables[i].DataSourceID], SourceTable: tables[i].SourceTable,
			Table: tables[i].Label, Column: one.Column, Codes: codes,
		})
	}
	text, err := json.Marshal(every)
	if err != nil {
		return nil, err
	}
	sealed, err := crypt.EncryptString(ctx, string(text))
	if err != nil {
		return nil, err
	}
	erasure := &models.LakeErasure{RequestedBy: tenant.Author(ctx), Status: models.LakeErasing, Signs: db.NewJSON(signs), Prints: db.NewJSON(hide.Prints()), Sealed: &sealed}

	return erasure, ordered(ctx, erasure, func(ctx context.Context) error { return tenant.Create(ctx, erasure) })
}

// ordered starts it, and leaves in the trail who asked.
func ordered(ctx context.Context, erasure *models.LakeErasure, save func(context.Context) error) error {
	details := audit.Details{"columns": len(erasure.Signs.V)}
	if err := audit.Change(ctx, models.LakePersonGone, audit.OfOrganization(ctx), details, save); err != nil {
		return err
	}

	return erasing(ctx, erasure)
}

func erasing(ctx context.Context, erasure *models.LakeErasure) error {
	_, err := workflow.Attribute("organization", tenant.Organization(ctx).ULID).
		StartOnce(ctx, fmt.Sprintf("lakes.erase.%s.%d", erasure.ULID, erasure.UpdatedAt.Unix()), EraseOne{ErasureID: erasure.ID})

	return err
}

// EraseAgain is for one that failed.
func EraseAgain(ctx context.Context, ulid string) (*models.LakeErasure, error) {
	erasure, err := tenant.Query[models.LakeErasure](ctx).WhereEq("ulid", ulid).First(ctx)
	if err != nil {
		return nil, err
	}
	if erasure.Status != models.LakeNotErased {
		return nil, api.Fail(http.StatusConflict, api.LakeRunning, "This person was erased, or is being erased now.")
	}

	return &erasure, ordered(ctx, &erasure, func(ctx context.Context) error {
		return model.Update(ctx, &erasure, db.Values{"status": models.LakeErasing, "error": nil})
	})
}

// EraseOne does what Erase asked for.
type EraseOne struct {
	ErasureID int64 `json:"erasure_id"`
}

func (EraseOne) WorkflowName() string { return "lakes.erase" }

func (e EraseOne) Handle(run *workflow.Run) error {
	_, err := run.Step("erase", func(ctx context.Context) (bool, error) { return true, e.noted(ctx, e.erase(ctx)) },
		workflow.Tries(6), workflow.Backoff(15*time.Second, time.Minute, 5*time.Minute), workflow.Timeout(30*time.Minute))

	return err
}

func (e EraseOne) Failed(ctx context.Context, failure error) error {
	ctx, erasure, err := e.open(ctx)
	if err != nil || erasure == nil {
		return err
	}
	slog.ErrorContext(ctx, "A person was not erased from the lake.", "erasure", erasure.ULID, "error", failure)

	return model.Update(ctx, erasure, db.Values{"status": models.LakeNotErased, "error": cmpOr(erasure.Error, api.LakeEngineFailed)})
}

// noted writes down why a try failed: the workflow only keeps the words of an error.
func (e EraseOne) noted(ctx context.Context, failure error) error {
	if failure == nil || ctx.Err() != nil {
		return failure
	}
	ctx, erasure, err := e.open(ctx)
	if err != nil || erasure == nil {
		return errors.Join(failure, err)
	}
	reason := api.LakeEngineFailed
	if said, ok := errors.AsType[*lake.Failure](failure); ok {
		switch {
		case said.Code == lake.Left:
			reason = api.LakeSomethingLeft
		case said.Code == lake.Store:
			reason = api.LakeStoreOff
		case said.Passing():
			reason = api.LakeEngineOff
		}
	}

	return errors.Join(failure, model.Update(ctx, erasure, db.Values{"error": reason}))
}

// open gives nothing when it is over.
func (e EraseOne) open(ctx context.Context) (context.Context, *models.LakeErasure, error) {
	erasure, err := tenant.Unscoped[models.LakeErasure]("a workflow only knows the id, and works in the organization of the row").WhereEq("id", e.ErasureID).First(ctx)
	if err != nil || erasure.Status != models.LakeErasing {
		return ctx, nil, ignoreMissing(err)
	}
	home, err := within(ctx, erasure.OrganizationID)
	if err != nil {
		return ctx, nil, ignoreMissing(err)
	}

	return home, &erasure, nil
}

func (e EraseOne) erase(ctx context.Context) error {
	ctx, erasure, err := e.open(ctx)
	if err != nil || erasure == nil {
		return err
	}
	if erasure.Sealed == nil {
		return errors.New("lakes: nobody knows who is to be erased")
	}
	text, err := crypt.DecryptString(ctx, *erasure.Sealed)
	if err != nil {
		return err
	}
	var values []string
	if err := json.Unmarshal([]byte(text), &values); err != nil {
		return err
	}

	return eraseFrom(ctx, erasure, erasure.CreatedAt, func(*affected, lake.Field, []string) ([]string, error) { return values, nil })
}

// affected is a table that has the columns of an erasure, with where they are in its list.
type affected struct {
	*models.LakeTable
	signs []int
}

func affectedBy(ctx context.Context, erasure *models.LakeErasure) ([]affected, error) {
	var found []affected
	for i, sign := range erasure.Signs.V {
		source, err := tenant.WithTrash[models.DataSource](ctx).WhereEq("ulid", sign.SourceULID).First(ctx)
		if db.IsNotFound(err) {
			continue // and its tables with it
		}
		if err != nil {
			return nil, err
		}
		tables, err := tenant.Query[models.LakeTable](ctx).WhereEq("data_source_id", source.ID).WhereEq("source_table", sign.SourceTable).Get(ctx)
		if err != nil {
			return nil, err
		}
		for t := range tables {
			at := slices.IndexFunc(found, func(one affected) bool { return one.ID == tables[t].ID })
			if at < 0 {
				at, found = len(found), append(found, affected{LakeTable: &tables[t]})
			}
			found[at].signs = append(found[at].signs, i)
		}
	}

	return found, nil
}

var errPublishing = errors.New("lakes: a copy that began before is being published")

// startOver stops the copies that began before, because their files may have the person. The next
// ones leave them out.
func startOver(ctx context.Context, table *models.LakeTable, before time.Time) error {
	runs, err := tenant.Query[models.LakeRun](ctx).WhereEq("lake_table_id", table.ID).WhereIn("status", going).Where("created_at", "<=", before).Get(ctx)
	if err != nil {
		return err
	}
	for i := range runs {
		if runs[i].Status == models.LakePublishing {
			return errPublishing
		}
		if err := Cancel(ctx, &runs[i]); err != nil {
			return err
		}
		err := db.Transaction(ctx, func(ctx context.Context) error {
			if err := tenant.Lock(ctx); err != nil {
				return err
			}

			return addRun(ctx, table, &models.LakeRun{Kind: runs[i].Kind, RequestedBy: runs[i].RequestedBy, Account: runs[i].Account, ArrivalID: runs[i].ArrivalID})
		})
		if err != nil {
			return err
		}
	}
	if err := forgetHeld(ctx, table); err != nil {
		return err
	}
	// How far each one had got says the keys of the last rows.
	_, err = tenant.Query[models.LakeRun](ctx).WhereEq("lake_table_id", table.ID).WhereNotIn("status", withFiles).
		Update(ctx, db.Values{"progress": db.NewJSON(models.LakeProgress{})})

	return err
}

// eraseFrom asks which values to look for in each column, because after a backup comes back only
// their codes are known.
func eraseFrom(ctx context.Context, erasure *models.LakeErasure, before time.Time, valuesOf func(*affected, lake.Field, []string) ([]string, error)) error {
	engine, err := Must(ctx)
	if err != nil {
		return err
	}
	tables, err := affectedBy(ctx, erasure)
	if err != nil {
		return err
	}
	var origins []int64
	var named []string
	for _, table := range tables {
		origins, named = append(origins, table.From()...), append(named, table.Name)
	}
	made, err := retire(ctx, engine, origins, named)
	if err != nil {
		return err
	}
	hide := hider(ctx)
	var signs []lake.Sign
	var of []int // the place of each one in the erasure
	for t := range tables {
		table := &tables[t]
		if err := startOver(ctx, table.LakeTable, before); err != nil {
			return err
		}
		if table.PublishedAt == nil || table.Fields == nil {
			continue
		}
		for _, i := range table.signs {
			at := slices.IndexFunc(table.Fields.V, func(field lake.Field) bool { return field.Name == erasure.Signs.V[i].Column })
			if at < 0 {
				continue
			}
			values, err := valuesOf(table, table.Fields.V[at], erasure.Signs.V[i].Codes)
			if err != nil {
				return err
			}
			for _, sign := range signsIn(hide, table.LakeTable, table.Fields.V[at], values) {
				signs, of = append(signs, sign), append(of, i)
			}
		}
	}
	places := slices.Clone(erasure.Signs.V)
	if len(signs) > 0 {
		found, err := engine.Erase(ctx, tenant.Organization(ctx).ULID, lake.Erasure{Signs: signs, Grace: int64(farewell)})
		if err != nil {
			return err
		}
		if err := pastGone(ctx); err != nil {
			return err
		}
		for i, rows := range found.Rows {
			places[of[i]].Rows += rows
		}
		for _, table := range tables {
			if rows, ok := found.Left[table.Name]; ok {
				if err := model.Update(ctx, table.LakeTable, db.Values{"rows": rows}); err != nil {
					return err
				}
			}
		}
		tell(ctx)
	}
	if err := remake(ctx, made); err != nil {
		return err
	}
	err = model.Update(ctx, erasure, db.Values{
		"status": models.LakeErased, "signs": db.NewJSON(places), "sealed": nil, "error": nil, "finished_at": date.Now(ctx),
	})
	if err != nil {
		return err
	}

	// The copies that begin again waited for the engine.
	return StartWaiting(ctx)
}

// hiderOf treats what is copied of a table, and leaves out whoever was erased from it.
func hiderOf(ctx context.Context, source *models.DataSource, table *models.LakeTable) (*lake.Hider, error) {
	hide := hider(ctx)
	erasures, err := tenant.Query[models.LakeErasure](ctx).Get(ctx)
	if err != nil {
		return nil, err
	}
	hide.Erased = map[string]map[string]bool{}
	for i := range erasures {
		for _, sign := range erasures[i].Signs.V {
			if sign.SourceULID != source.ULID || sign.SourceTable != table.SourceTable {
				continue
			}
			if !knows(hide, erasures[i].Prints.V) {
				return nil, problem(api.LakeKeyUnknown) // they would come back, and nobody would know
			}
			if hide.Erased[sign.Column] == nil {
				hide.Erased[sign.Column] = map[string]bool{}
			}
			for _, code := range sign.Codes {
				hide.Erased[sign.Column][code] = true
			}
		}
	}

	return hide, nil
}

// Gone is an erasure outside of the database, for the ones that a backup is older than. It has
// codes, and nobody's data.
type Gone struct {
	Organization string            `json:"organization"`
	ULID         string            `json:"ulid"`
	Prints       []string          `json:"prints"`
	Signs        []models.LakeSign `json:"signs"`
}

// Everybody gives each erasure of the installation.
func Everybody(ctx context.Context, give func(Gone) error) error {
	return eachErasure(ctx, func(ctx context.Context, erasure *models.LakeErasure) error {
		return give(Gone{tenant.Organization(ctx).ULID, erasure.ULID, erasure.Prints.V, erasure.Signs.V})
	})
}

func eachErasure(ctx context.Context, do func(context.Context, *models.LakeErasure) error) error {
	erasures, err := tenant.Unscoped[models.LakeErasure]("a backup has every organization, and each erasure is repeated in its own").OrderBy("id").Get(ctx)
	if err != nil {
		return err
	}
	for i := range erasures {
		ctx, err := within(ctx, erasures[i].OrganizationID)
		if err == nil {
			err = do(ctx, &erasures[i])
		}
		if ignoreMissing(err) != nil {
			return err
		}
	}

	return nil
}

// Remember takes an erasure that this database does not know. It is false when it does, or when it
// does not know the organization.
func Remember(ctx context.Context, gone Gone) (bool, error) {
	home, err := model.Query[models.Organization]().WhereEq("ulid", gone.Organization).First(ctx)
	if err != nil {
		return false, ignoreMissing(err)
	}
	ctx = tenant.WithOrganization(ctx, &home)
	known, err := tenant.Query[models.LakeErasure](ctx).WhereEq("ulid", gone.ULID).Exists(ctx)
	if err != nil || known {
		return false, err
	}

	return true, tenant.Create(ctx, &models.LakeErasure{ULID: gone.ULID, Status: models.LakeErased, Prints: db.NewJSON(gone.Prints), Signs: db.NewJSON(gone.Signs)})
}

// Repeat erases again everybody who was erased, from a lake that came from a backup.
func Repeat(ctx context.Context) (int, error) {
	count := 0
	err := eachErasure(ctx, func(ctx context.Context, erasure *models.LakeErasure) error {
		if !knows(hider(ctx), erasure.Prints.V) {
			return errors.New("somebody was erased with an APP_KEY that is not here: put it in APP_PREVIOUS_KEYS, and run this again")
		}
		count++

		return eraseFrom(ctx, erasure, date.Now(ctx), func(table *affected, field lake.Field, codes []string) ([]string, error) {
			return behind(ctx, table.Name, field.Name, codes)
		})
	})

	return count, err
}

// behind are the values of a column that have one of the codes, or are one.
func behind(ctx context.Context, table, column string, codes []string) ([]string, error) {
	home, err := Home(ctx)
	if err != nil || home == nil {
		return nil, err
	}
	hide := hider(ctx)
	var values []string
	err = services.From(ctx).Databases.Extract(ctx, home, "SELECT DISTINCT CAST("+quoted(column)+" AS VARCHAR) FROM "+quoted(table), nil, func(row []any) error {
		text, ok := row[0].(string)
		if ok && (slices.Contains(codes, text) || slices.ContainsFunc(hide.Codes(text), func(code string) bool { return slices.Contains(codes, code) })) {
			values = append(values, text)
		}

		return nil
	})

	return values, err
}
