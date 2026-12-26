package lakes

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/audit"
	"app/engine/lake"
	"app/models"
	"app/permissions"
	"app/rowaccess"
	"app/tenant"
)

const (
	mostPlans = 10 // waiting for a person, in an organization
	planLasts = 24 * time.Hour
)

// Plans are the ones that the member may know of, as Tables.
func Plans(ctx context.Context, may *permissions.Permissions) (*model.Builder[models.LakePlan], error) {
	allowed, err := rowaccess.MayUseCopies(ctx)
	if err != nil {
		return nil, err
	}
	query := tenant.Query[models.LakePlan](ctx)
	if !allowed {
		return query.WhereNull("id"), nil
	}

	return permissions.Except(query, may, models.DataSourceSubject, "data_source_id"), nil
}

// FindPlan gives a plan to who could have made it, with its source.
func FindPlan(ctx context.Context, may *permissions.Permissions, ulid string) (*models.LakePlan, *models.DataSource, error) {
	query, err := Plans(ctx, may)
	if err != nil {
		return nil, nil, err
	}
	plan, err := query.WhereEq("ulid", ulid).First(ctx)
	if err != nil {
		return nil, nil, err
	}
	from, err := tenant.Query[models.DataSource](ctx).WhereEq("id", plan.DataSourceID).First(ctx)
	if err != nil {
		return nil, nil, err
	}
	source, err := Source(ctx, may, from.ULID)

	return &plan, source, err
}

// WishOf is how a table is copied now, for who changes a part of it.
func WishOf(table *models.LakeTable) *Wish {
	wish := wishOf(choiceOf(table))
	wish.Personal = saidOf(table)

	return wish
}

func wishOf(choice *models.LakeChoice) *Wish {
	wish := &Wish{Label: choice.Label, Mode: choice.Mode, Key: choice.Key, Checks: choice.Checks, Rhythm: choice.Rhythm, Treatments: map[string]lake.Treatment{}}
	if choice.ChangedColumn != nil {
		wish.ChangedColumn = *choice.ChangedColumn
	}
	for _, column := range choice.Columns {
		wish.Treatments[column.Name] = column.Treatment
	}

	return wish
}

// saidOf is what people said that the columns of a table are. A plan has no say in it.
func saidOf(table *models.LakeTable) map[string]lake.Personal {
	said := map[string]lake.Personal{}
	if table != nil {
		for _, column := range table.Columns.V {
			said[column.Name] = column.Personal
		}
	}

	return said
}

func choiceOf(table *models.LakeTable) *models.LakeChoice {
	choice := &models.LakeChoice{
		Label: table.Label, Columns: table.Columns.V, Key: table.Key.V, Mode: table.Mode, ChangedColumn: table.ChangedColumn, Checks: table.Checks.V,
	}
	if table.Rhythm != nil {
		choice.Rhythm = &table.Rhythm.V
	}

	return choice
}

// sealOf changes with anything that a person reads before approving.
func sealOf(plan *models.LakePlan) (string, error) {
	written, err := json.Marshal([]any{plan.DataSourceID, plan.SourceTable, plan.LakeTableID, plan.Before, plan.Choice}, json.Deterministic(true))
	sum := sha256.Sum256(written)

	return hex.EncodeToString(sum[:]), err
}

// opened are the columns with personal data that a wish would bring as they are, and that the
// table does not have like that already.
func opened(choice *models.LakeChoice, table *models.LakeTable) []string {
	var names []string
	for _, column := range choice.Columns {
		if column.Personal == "" || column.Treatment != lake.Keep {
			continue
		}
		if table != nil {
			if had := columnOf(table, column.Name); had != nil && had.Treatment == lake.Keep {
				continue
			}
		}
		names = append(names, column.Name)
	}

	return names
}

// fill writes in a plan what the wish comes to with what the database has now.
func fill(ctx context.Context, plan *models.LakePlan, source *models.DataSource, table *models.LakeTable, wish *Wish) error {
	draft := models.LakeTable{}
	plan.Before = nil
	if table != nil {
		draft = *table
		plan.Before = new(db.NewJSON(*choiceOf(table)))
	}
	draft.SourceTable = plan.SourceTable
	if err := wish.on(ctx, source, &draft); err != nil {
		return err
	}
	plan.Choice = db.NewJSON(*choiceOf(&draft))
	described, err := described(ctx, source, plan.SourceTable, time.Minute)
	if err != nil {
		return err
	}
	plan.Rows = described.RowCount
	plan.Seal, err = sealOf(plan)

	return err
}

// Propose keeps a plan for a person to approve. Nothing is copied. With a table it changes that
// one. Whoever proposes may be a program that read something in the data, so it cannot open
// what is personal, say that it is not, or take a check away: people do that themselves.
func Propose(ctx context.Context, source *models.DataSource, name string, table *models.LakeTable, wish *Wish) (*models.LakePlan, error) {
	if _, err := Must(ctx); err != nil {
		return nil, err
	}
	plan := &models.LakePlan{
		DataSourceID: source.ID, SourceTable: name, Status: models.LakePlanWaiting, ProposedBy: tenant.Author(ctx), ExpiresAt: date.Now(ctx).Add(planLasts),
	}
	if table != nil {
		plan.LakeTableID, plan.Changes = &table.ID, true
	}
	wish.Personal = saidOf(table)
	if err := fill(ctx, plan, source, table, wish); err != nil {
		return nil, err
	}
	if names := opened(&plan.Choice.V, table); len(names) > 0 {
		return nil, refused("columns", fmt.Sprintf("The column %q has personal data. In a plan it can be left out, masked or coded: only a person copies it as it is, in the studio.", names[0]))
	}
	err := db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		waiting, err := tenant.Query[models.LakePlan](ctx).WhereEq("status", models.LakePlanWaiting).Where("expires_at", ">", date.Now(ctx)).Count(ctx)
		if err != nil {
			return err
		}
		if waiting >= mostPlans {
			return api.Fail(http.StatusConflict, api.LakeManyPlans, fmt.Sprintf("There are already %d plans waiting for a person. One of them has to be decided first.", mostPlans))
		}
		if err := tenant.Create(ctx, plan); err != nil {
			return err
		}

		return audit.Record(ctx, models.LakePlanned, audit.OfLakePlan(plan), nil)
	})

	return plan, err
}

var errDrifted = errors.New("lakes: the plan is not what would be done now")

// Approve does what a person saw, and nothing else: the seal is the one of the plan on their
// screen. The source, the table and what they may do are looked at again, and when the result
// would be another, the plan is written again for them to read.
func Approve(ctx context.Context, plan *models.LakePlan, source *models.DataSource, seal string) error {
	if err := waiting(ctx, plan); err != nil {
		return err
	}
	if seal != plan.Seal {
		return changed()
	}
	var table *models.LakeTable
	if plan.Changes {
		if plan.LakeTableID == nil {
			return noLonger()
		}
		found, err := tenant.Query[models.LakeTable](ctx).WhereEq("id", *plan.LakeTableID).First(ctx)
		if err != nil {
			return err
		}
		table = &found
	}
	wish := wishOf(&plan.Choice.V)
	wish.Personal = saidOf(table)
	// It runs with the change, so either both are there or none is.
	settle := func(ctx context.Context, made *models.LakeTable) error {
		now := *plan
		now.Choice = db.NewJSON(*choiceOf(made))
		if table != nil {
			now.Before = new(db.NewJSON(*choiceOf(table)))
		}
		now.LakeTableID = plan.LakeTableID
		if would, err := sealOf(&now); err != nil {
			return err
		} else if would != seal {
			return errDrifted
		}
		if err := decide(ctx, plan, models.LakePlanApproved, db.Values{"lake_table_id": made.ID}); err != nil {
			return err
		}

		return audit.Record(ctx, models.LakePlanLetIn, audit.OfLakePlan(plan), nil)
	}
	var err error
	if table == nil {
		_, err = create(ctx, source, plan.SourceTable, wish, settle)
	} else {
		err = edit(ctx, source, table, wish, settle)
	}
	if !errors.Is(err, errDrifted) {
		return err
	}
	if err := write(ctx, plan, source, table, wish); err != nil {
		return err
	}

	return changed()
}

// write puts in the plan what it would do now.
func write(ctx context.Context, plan *models.LakePlan, source *models.DataSource, table *models.LakeTable, wish *Wish) error {
	now := *plan
	if err := fill(ctx, &now, source, table, wish); err != nil {
		return err
	}
	if names := opened(&now.Choice.V, table); len(names) > 0 {
		// It was found to be personal only now.
		for _, name := range names {
			wish.Treatments[name] = lake.LeaveOut
		}
		if err := fill(ctx, &now, source, table, wish); err != nil {
			return err
		}
	}

	return model.Update(ctx, plan, db.Values{"choice": now.Choice, "before": now.Before, "rows": now.Rows, "seal": now.Seal})
}

// Refuse ends a plan that nobody wants.
func Refuse(ctx context.Context, plan *models.LakePlan) error {
	if err := waiting(ctx, plan); err != nil {
		return err
	}

	return audit.Change(ctx, models.LakePlanDropped, audit.OfLakePlan(plan), nil, func(ctx context.Context) error {
		return decide(ctx, plan, models.LakePlanRefused, nil)
	})
}

// decide is for only one of the people who do it at the same time.
func decide(ctx context.Context, plan *models.LakePlan, status string, values db.Values) error {
	now := date.Now(ctx)
	all := db.Values{"status": status, "decided_by": tenant.Author(ctx), "decided_at": now, "updated_at": now}
	for name, value := range values {
		all[name] = value
	}
	done, err := tenant.Query[models.LakePlan](ctx).WhereEq("id", plan.ID).WhereEq("status", models.LakePlanWaiting).WhereEq("seal", plan.Seal).Update(ctx, all)
	if err != nil {
		return err
	}
	if done == 0 {
		return noLonger()
	}
	*plan, err = tenant.Query[models.LakePlan](ctx).WhereEq("id", plan.ID).First(ctx)

	return err
}

func waiting(ctx context.Context, plan *models.LakePlan) error {
	if plan.State(date.Now(ctx)) != models.LakePlanWaiting {
		return noLonger()
	}

	return nil
}

func noLonger() error {
	return api.Fail(http.StatusConflict, api.LakePlanOver, "This plan is not waiting any more: it was decided, or its time is over.")
}

func changed() error {
	return api.Fail(http.StatusConflict, api.LakePlanChanged, "The plan is not the one that you saw: something changed since. Read it again before you approve it.")
}

// PlansAround has what a list of plans says of others: people, sources and tables.
func PlansAround(ctx context.Context, plans []models.LakePlan) (people map[int64]string, sources map[int64]models.DataSource, tables map[int64]string, err error) {
	people, sources, tables = map[int64]string{}, map[int64]models.DataSource{}, map[int64]string{}
	var ids, from, to []int64
	for i := range plans {
		for _, id := range []*int64{plans[i].ProposedBy, plans[i].DecidedBy} {
			if id != nil {
				ids = append(ids, *id)
			}
		}
		from = append(from, plans[i].DataSourceID)
		if plans[i].LakeTableID != nil {
			to = append(to, *plans[i].LakeTableID)
		}
	}
	users, err := model.Query[models.User]().WhereIn("id", slices.Compact(ids)).Get(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	for i := range users {
		people[users[i].ID] = users[i].Name
	}
	found, err := tenant.Query[models.DataSource](ctx).WhereIn("id", from).Get(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	for i := range found {
		sources[found[i].ID] = found[i]
	}
	copied, err := tenant.Query[models.LakeTable](ctx).WhereIn("id", to).Get(ctx)
	for i := range copied {
		tables[copied[i].ID] = copied[i].ULID
	}

	return people, sources, tables, err
}
