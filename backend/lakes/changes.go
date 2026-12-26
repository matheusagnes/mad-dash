package lakes

import (
	"context"
	"maps"
	"net/http"
	"slices"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/audit"
	"app/engine/lake"
	"app/engine/transport"
	"app/models"
	"app/tenant"
)

// as gives the columns the names that they have in the lake, for the ones that somebody joined to a
// column that was there before.
func (o *Offer) as(chosen []lake.Column) {
	for _, had := range chosen {
		at := slices.IndexFunc(o.Columns, func(column lake.Column) bool { return column.Name == had.From })
		if had.From == "" || at < 0 {
			continue
		}
		// Another column that got the old name since has no place in the lake.
		without := func(name string) bool { return name == had.Name }
		o.Key, o.KeyChoices, o.Marks = slices.DeleteFunc(o.Key, without), slices.DeleteFunc(o.KeyChoices, without), slices.DeleteFunc(o.Marks, without)
		delete(o.Notes, had.Name)
		o.Columns[at].Name, o.Columns[at].From = had.Name, had.From
		o.Columns = slices.DeleteFunc(o.Columns, func(column lake.Column) bool { return column.Name == had.Name && column.From != had.From })
		for _, names := range [][]string{o.Key, o.KeyChoices, o.Marks} {
			if i := slices.Index(names, had.From); i >= 0 {
				names[i] = had.Name
			}
		}
		if notes, ok := o.Notes[had.From]; ok {
			delete(o.Notes, had.From)
			o.Notes[had.Name] = notes
		}
	}
}

// differences are what somebody has to know of the columns that a source has now.
func differences(engine string, table *models.LakeTable, now map[string]*transport.Field) []models.LakeChange {
	var found []models.LakeChange
	taken := map[string]bool{}
	for _, column := range table.Columns.V {
		taken[column.Name], taken[column.Source()] = true, true
		change := models.LakeChange{Name: column.Name, Was: column.Type, Personal: column.Personal, Needed: table.Needs(column.Name)}
		field := now[column.Source()]
		switch {
		case column.Treatment == lake.LeaveOut:
			continue
		case field == nil && !column.Gone:
			change.Kind = models.LakeColumnGone
		case field != nil && column.Treatment == lake.Keep:
			kind, ok := lake.TypeOf(engine, field.Type)
			if ok && takes(table, column, kind) {
				continue
			}
			change.Kind, change.Native, change.Type = models.LakeColumnType, field.Type, kind
		default:
			continue
		}
		found = append(found, change)
	}
	var added []models.LakeChange
	for _, name := range slices.Sorted(maps.Keys(now)) {
		if kind, ok := lake.TypeOf(engine, now[name].Type); ok && !taken[name] {
			added = append(added, models.LakeChange{Kind: models.LakeColumnNew, Name: name, Native: now[name].Type, Type: kind, Personal: lake.Detect(name, nil)})
		}
	}
	suggest(found, added)

	return slices.Concat(found, added)
}

// takes tells whether the lake has room for what comes. The type that was chosen may be narrower than
// the one that is published, which grows by itself.
func takes(table *models.LakeTable, column lake.Column, kind string) bool {
	if column.Type == kind {
		return true
	}
	if !lake.Fits(column.Type, kind) {
		return false
	}
	if table.Fields == nil {
		return true
	}
	at := slices.IndexFunc(table.Fields.V, func(field lake.Field) bool { return field.Name == column.Name })

	return at < 0 || lake.Fits(table.Fields.V[at].Type, kind)
}

// suggest says which new column may be the one that is gone: the only one that its values fit in, when
// no other that is gone could be it too.
func suggest(gone, added []models.LakeChange) {
	like := map[string][]int{}
	for i := range gone {
		if gone[i].Kind != models.LakeColumnGone {
			continue
		}
		var may []string
		for _, one := range added {
			if one.Type == gone[i].Was {
				may = append(may, one.Name)
			}
		}
		if len(may) == 1 {
			like[may[0]] = append(like[may[0]], i)
		}
	}
	for name, all := range like {
		if len(all) == 1 {
			gone[all[0]].Like = name
		}
	}
}

func noted(changes []models.LakeChange) *db.JSON[[]models.LakeChange] {
	if len(changes) == 0 {
		return nil
	}

	return new(db.NewJSON(changes))
}

// notice remembers what is another in the source, for a person to decide.
func (j *job) notice(now map[string]*transport.Field) error {
	found := differences(j.source.Engine, j.table, now)
	if slices.Equal(found, j.table.Changed()) {
		return nil
	}

	return model.Update(j.ctx, j.table, db.Values{"changes": noted(found)})
}

// takesAway is for a run that takes something out of the lake, which waits for nobody.
func (j *job) takesAway() bool {
	return j.run.Kind == models.LakeKeys || j.run.Kind == models.LakeForget
}

// mustDecide tells whether nothing can be copied before a person says what to do.
func (j *job) mustDecide() bool {
	return !j.takesAway() && slices.ContainsFunc(j.table.Changed(), func(change models.LakeChange) bool { return change.Kind == models.LakeColumnType })
}

// What a person may decide about a change.
const (
	CopyColumn   = "copy"
	LeaveColumn  = "leave_out"
	KeepColumn   = "keep"   // empty in the rows that come from now on
	RemoveColumn = "remove" // out of the lake
	JoinColumn   = "join"   // it is the new one, with another name
	AcceptType   = "accept"
)

var Decisions = []string{CopyColumn, LeaveColumn, KeepColumn, RemoveColumn, JoinColumn, AcceptType}

// Settle does what somebody decided about a column that changed in the source. What changes the rows
// that are there asks for all of them again.
func Settle(ctx context.Context, source *models.DataSource, table *models.LakeTable, name, decision string) error {
	if _, err := Must(ctx); err != nil {
		return err
	}
	at := slices.IndexFunc(table.Changed(), func(change models.LakeChange) bool { return change.Name == name })
	if at < 0 {
		return refused("column", "Nothing about this column waits for a decision.")
	}
	change := table.Changed()[at]
	edited := *table
	edited.Columns = db.NewJSON(slices.Clone(table.Columns.V))
	whole, err := settled(ctx, source, &edited, &change, decision)
	if err != nil {
		return err
	}
	if len(copied(&edited)) == 0 {
		return refused("columns", "Choose at least one column.")
	}
	without := func(check lake.Check) bool {
		return slices.ContainsFunc(check.Columns, func(name string) bool {
			return !slices.ContainsFunc(copied(&edited), func(column lake.Column) bool { return column.Name == name })
		})
	}
	rest := slices.DeleteFunc(slices.Clone(table.Changed()), func(one models.LakeChange) bool {
		return one.Name == name || decision == JoinColumn && one.Kind == models.LakeColumnNew && one.Name == change.Like
	})
	// Another one that is gone may have been taken for a column that has its place now.
	for i := range rest {
		if !slices.ContainsFunc(rest, func(one models.LakeChange) bool { return one.Kind == models.LakeColumnNew && one.Name == rest[i].Like }) {
			rest[i].Like = ""
		}
	}
	values := db.Values{"columns": edited.Columns, "changes": noted(rest), "checks": db.NewJSON(slices.DeleteFunc(slices.Clone(table.Checks.V), without))}
	if whole {
		values["mark"], values["forget_past"] = nil, table.ForgetPast || stricter(table.Columns.V, edited.Columns.V)
	}
	err = db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		now, err := tenant.Query[models.LakeTable](ctx).WhereEq("id", table.ID).First(ctx)
		if err != nil {
			return err
		}
		if !slices.Equal(now.Changed(), table.Changed()) || !slices.Equal(now.Columns.V, table.Columns.V) {
			return refused("column", "The table changed a moment ago. Look at it again.")
		}
		open, err := tenant.Query[models.LakeRun](ctx).WhereEq("open_table_id", table.ID).Exists(ctx)
		if err != nil {
			return err
		}
		if open {
			return api.Fail(http.StatusConflict, api.LakeRunning, "This table is being copied. Wait for it to end, or cancel it.")
		}
		if err := model.Update(ctx, table, values); err != nil {
			return err
		}
		details := chosen(table)
		details["column"], details["decision"] = name, decision
		if err := audit.Record(ctx, models.LakeEdited, audit.OfLakeTable(table), details); err != nil || !whole {
			return err
		}

		return add(ctx, table, tenant.Author(ctx), models.LakeWhole)
	})
	if err != nil {
		return err
	}
	if decision == KeepColumn { // the copies stopped for it
		return Ask(ctx, table, tenant.Author(ctx), false)
	}

	return StartWaiting(ctx)
}

// settled writes a decision in the columns, and tells whether all of the rows have to come again.
func settled(ctx context.Context, source *models.DataSource, table *models.LakeTable, change *models.LakeChange, decision string) (whole bool, err error) {
	columns := table.Columns.V
	at := slices.IndexFunc(columns, func(column lake.Column) bool { return column.Name == change.Name })
	switch change.Kind + " " + decision {
	case "new leave_out":
		table.Columns = db.NewJSON(append(columns, lake.Column{
			Name: change.Name, Native: change.Native, Type: change.Type, Personal: change.Personal, Treatment: lake.LeaveOut,
		}))

		return false, nil
	case "new copy":
		column, err := offered(ctx, source, table, change.Name)
		if err != nil {
			return false, err
		}
		if column.Personal != "" {
			return false, refused("personal", "This column has personal data. Choose what to do with it where all of the columns are.")
		}
		column.Treatment = lake.Keep
		table.Columns = db.NewJSON(append(columns, *column))

		return true, nil
	case "gone keep":
		if !change.Needed {
			columns[at].Gone = true

			return false, nil
		}
	case "gone remove":
		if !change.Needed {
			table.Columns = db.NewJSON(slices.Delete(columns, at, at+1))

			return true, nil
		}
	case "gone join":
		if change.Like == "" {
			break
		}
		column, err := offered(ctx, source, table, change.Like)
		if err != nil {
			return false, err
		}
		if column.Personal != "" && column.Personal != columns[at].Personal {
			return false, refused("personal", "The new column has personal data, and the one of before had not.")
		}
		columns[at].From, columns[at].Native, columns[at].Type = column.Source(), column.Native, column.Type
		if change.Needed && !lake.CanOrder(source.Engine, columns[at]) {
			break
		}

		return true, nil
	case "type accept":
		columns[at].Native, columns[at].Type = change.Native, change.Type
		marks := table.ChangedColumn != nil && *table.ChangedColumn == change.Name
		if change.Type == "" || table.HasKey(change.Name) && !lake.CanOrder(source.Engine, columns[at]) || marks && !lake.CanMark(change.Type) {
			break
		}

		return true, nil
	case "type remove":
		if !change.Needed {
			columns[at].Treatment = lake.LeaveOut

			return true, nil
		}
	}

	return false, refused("decision", "This cannot be decided like this. Change how the table is copied.")
}

// offered is a column with what its values say about people, which its name alone does not tell.
func offered(ctx context.Context, source *models.DataSource, table *models.LakeTable, name string) (*lake.Column, error) {
	offer, err := Look(ctx, source, table.SourceTable)
	if err != nil {
		return nil, err
	}
	at := slices.IndexFunc(offer.Columns, func(column lake.Column) bool { return column.Name == name })
	if at < 0 {
		return nil, refused("column", "The table changed a moment ago. Look at it again.")
	}

	return &offer.Columns[at], nil
}
