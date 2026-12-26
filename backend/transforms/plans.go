package transforms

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
	"app/content"
	"app/models"
	"app/permissions"
	"app/tenant"
)

const (
	mostPlans = 10 // waiting for a person, in an organization
	planLasts = 24 * time.Hour
)

// Plans are the last ones, for who could make what they ask for.
func Plans(ctx context.Context, may *permissions.Permissions) ([]models.TransformPlan, error) {
	found, err := tenant.Query[models.TransformPlan](ctx).OrderByDesc("id").Limit(50).Get(ctx)
	if err != nil {
		return nil, err
	}
	allowed := map[int64]bool{}
	for i := range found {
		id := found[i].DataSourceID
		if _, known := allowed[id]; known {
			continue
		}
		_, err := sourceByID(ctx, may, id)
		if _, no := errors.AsType[*api.Error](err); err != nil && !no && !db.IsNotFound(err) {
			return nil, err
		}
		allowed[id] = err == nil
	}

	return slices.DeleteFunc(found, func(plan models.TransformPlan) bool { return !allowed[plan.DataSourceID] }), nil
}

// FindPlan gives a plan to who could have made it, with its source. A plan has the query, which tells what
// is in the tables.
func FindPlan(ctx context.Context, may *permissions.Permissions, ulid string) (*models.TransformPlan, *models.DataSource, error) {
	plan, err := tenant.Query[models.TransformPlan](ctx).WhereEq("ulid", ulid).First(ctx)
	if err != nil {
		return nil, nil, err
	}
	source, err := sourceByID(ctx, may, plan.DataSourceID)

	return &plan, source, err
}

func sourceByID(ctx context.Context, may *permissions.Permissions, id int64) (*models.DataSource, error) {
	source, err := tenant.Query[models.DataSource](ctx).WhereEq("id", id).First(ctx)
	if err != nil {
		return nil, err
	}

	return &source, mayMake(ctx, may, &source)
}

// WishOf is how a table is made now, for who changes a part of it.
func WishOf(ctx context.Context, may *permissions.Permissions, made *models.Transform) (*Wish, error) {
	now, err := chosen(ctx, made)
	if err != nil {
		return nil, err
	}

	return wishOf(ctx, may, now)
}

func wishOf(ctx context.Context, may *permissions.Permissions, asked *models.TransformWish) (*Wish, error) {
	wish := &Wish{
		Name: asked.Name, Label: asked.Label, Description: asked.Description, SQL: asked.SQL, Mode: asked.Mode, ChangedColumn: asked.ChangedColumn,
		Overlap: asked.Overlap, Key: asked.Key, Tags: asked.Tags, Checks: asked.Checks,
	}
	if asked.DatasetULID == nil || asked.Question == nil {
		return wish, nil
	}
	var err error
	if wish.Dataset, err = content.Find[models.Dataset](ctx, may, *asked.DatasetULID); err != nil {
		return nil, err
	}
	wish.Question, err = decode(*asked.Question)

	return wish, err
}

// chosen is what somebody decided about a table.
func chosen(ctx context.Context, made *models.Transform) (*models.TransformWish, error) {
	wish := &models.TransformWish{
		Name: made.Name, Label: made.Label, Description: made.Description, SQL: made.SQL, Question: made.Question, Mode: made.Mode, ChangedColumn: made.ChangedColumn,
		Overlap: made.Overlap, Key: made.Key.V, Tags: made.Tags.V, Checks: made.Checks.V,
	}
	if made.DatasetID != nil {
		dataset, err := tenant.WithTrash[models.Dataset](ctx).WhereEq("id", *made.DatasetID).First(ctx)
		if err != nil {
			return nil, err
		}
		wish.DatasetULID = &dataset.ULID
	}

	return wish, nil
}

// sealOf changes with anything that a person reads before approving.
func sealOf(plan *models.TransformPlan) (string, error) {
	written, err := json.Marshal([]any{plan.DataSourceID, plan.TransformID, plan.Wish, plan.Before, plan.Columns}, json.Deterministic(true))
	sum := sha256.Sum256(written)

	return hex.EncodeToString(sum[:]), err
}

// fill writes in a plan what the wish comes to now. The table that it changes is as the database has it.
func fill(ctx context.Context, plan *models.TransformPlan, source *models.DataSource, table *models.Transform, wish *Wish) error {
	draft := models.Transform{DataSourceID: source.ID, Name: wish.Name}
	plan.Before = nil
	if table != nil {
		now, err := chosen(ctx, table)
		if err != nil {
			return err
		}
		draft, plan.Before = *table, new(db.NewJSON(*now))
	}
	if err := wish.on(ctx, source, &draft); err != nil {
		return err
	}
	if err := inOrder(ctx, &draft); err != nil {
		return err
	}
	asked, err := chosen(ctx, &draft)
	if err != nil {
		return err
	}
	plan.Wish, plan.Columns = db.NewJSON(*asked), db.NewJSON(wish.columns)
	plan.Seal, err = sealOf(plan)

	return err
}

// Propose keeps a plan for a person to approve, and makes nothing. With a table it changes that one, and
// the checks that it has stay: whoever proposes may be a program that read something in the data.
func Propose(ctx context.Context, source *models.DataSource, table *models.Transform, wish *Wish) (*models.TransformPlan, error) {
	plan := &models.TransformPlan{
		DataSourceID: source.ID, Status: models.LakePlanWaiting, ProposedBy: tenant.Author(ctx), ExpiresAt: date.Now(ctx).Add(planLasts),
	}
	if table != nil {
		if table.Code != nil {
			return nil, personOnly() // a plan does not show the code, which would go away
		}
		plan.TransformID, plan.Changes = &table.ID, true
		wish.Checks = append(slices.Clone(table.Checks.V), wish.Checks...)
	} else if !tableName.MatchString(wish.Name) {
		return nil, badName()
	} else if taken, err := tenant.Query[models.LakeTable](ctx).WhereEq("name", wish.Name).Exists(ctx); err != nil || taken {
		if err == nil {
			err = refused("name", "taken", "The lake already has a table with this name.")
		}

		return nil, err
	}
	if err := fill(ctx, plan, source, table, wish); err != nil {
		return nil, err
	}
	err := db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		waiting, err := tenant.Query[models.TransformPlan](ctx).WhereEq("status", models.LakePlanWaiting).Where("expires_at", ">", date.Now(ctx)).Count(ctx)
		if err != nil {
			return err
		}
		if waiting >= mostPlans {
			return api.Fail(http.StatusConflict, api.LakeManyPlans, fmt.Sprintf("There are already %d plans waiting for a person. One of them has to be decided first.", mostPlans))
		}
		if err := tenant.Create(ctx, plan); err != nil {
			return err
		}

		return audit.Record(ctx, models.TransformPlanned, audit.OfTransformPlan(plan), nil)
	})

	return plan, err
}

var errDrifted = errors.New("transforms: the plan is not what would be done now")

// Approve does what a person saw, and nothing else: the seal is the one of the plan on their screen. What
// they may do, the plan and the table are looked at again in the transaction of the change. When the
// result would be another, nothing is made and the plan is written again for them to read.
func Approve(ctx context.Context, may *permissions.Permissions, plan *models.TransformPlan, source *models.DataSource, seal string) error {
	if plan.State(date.Now(ctx)) != models.LakePlanWaiting {
		return noLonger()
	}
	if seal != plan.Seal {
		return anotherPlan()
	}
	wish, err := wishOf(ctx, may, &plan.Wish.V)
	if err != nil {
		return err
	}
	var table *models.Transform
	if plan.Changes {
		if table, err = changedBy(ctx, plan); err != nil {
			return err
		}
	}
	settle := func(ctx context.Context, made *models.Transform) error {
		// Somebody may have closed a connection to them since the request began.
		may, err := permissions.Of(ctx)
		if err != nil {
			return err
		}
		if _, err := sourceByID(ctx, may, source.ID); err != nil {
			return err
		}
		now := *plan
		now.Columns = db.NewJSON(wish.columns)
		if plan.Changes {
			table, err := changedBy(ctx, plan)
			if err != nil {
				return err
			}
			before, err := chosen(ctx, table)
			if err != nil {
				return err
			}
			now.Before = new(db.NewJSON(*before))
		}
		if would, err := sealOf(&now); err != nil {
			return err
		} else if would != seal {
			return errDrifted
		}
		if err := decide(ctx, plan, models.LakePlanApproved, db.Values{"transform_id": made.ID}); err != nil {
			return err
		}

		return audit.Record(ctx, models.TransformPlanLetIn, audit.OfTransformPlan(plan), nil)
	}
	if table == nil {
		_, err = create(ctx, source, wish, settle)
	} else {
		err = edit(ctx, source, table, wish, nil, settle)
	}
	if !errors.Is(err, errDrifted) {
		return err
	}
	if plan.Changes {
		if table, err = changedBy(ctx, plan); err != nil {
			return err
		}
	}
	now := *plan
	if err := fill(ctx, &now, source, table, wish); err != nil {
		return err
	}
	_, err = tenant.Query[models.TransformPlan](ctx).WhereEq("id", plan.ID).WhereEq("status", models.LakePlanWaiting).WhereEq("seal", plan.Seal).
		Update(ctx, db.Values{"wish": now.Wish, "before": now.Before, "columns": now.Columns, "seal": now.Seal, "updated_at": date.Now(ctx)})
	if err != nil {
		return err
	}

	return anotherPlan()
}

func changedBy(ctx context.Context, plan *models.TransformPlan) (*models.Transform, error) {
	if plan.TransformID == nil {
		return nil, noLonger()
	}
	table, err := tenant.Query[models.Transform](ctx).WhereEq("id", *plan.TransformID).First(ctx)
	if db.IsNotFound(err) || err == nil && table.Code != nil {
		return nil, noLonger()
	}

	return &table, err
}

// Refuse ends a plan that nobody wants.
func Refuse(ctx context.Context, plan *models.TransformPlan) error {
	if plan.State(date.Now(ctx)) != models.LakePlanWaiting {
		return noLonger()
	}

	return audit.Change(ctx, models.TransformPlanDropped, audit.OfTransformPlan(plan), nil, func(ctx context.Context) error {
		return decide(ctx, plan, models.LakePlanRefused, nil)
	})
}

// decide is for only one of the people who do it at the same time, and only while the plan waits.
func decide(ctx context.Context, plan *models.TransformPlan, status string, values db.Values) error {
	now := date.Now(ctx)
	all := db.Values{"status": status, "decided_by": tenant.Author(ctx), "decided_at": now, "updated_at": now}
	for name, value := range values {
		all[name] = value
	}
	done, err := tenant.Query[models.TransformPlan](ctx).WhereEq("id", plan.ID).WhereEq("status", models.LakePlanWaiting).WhereEq("seal", plan.Seal).
		Where("expires_at", ">", now).Update(ctx, all)
	if err != nil {
		return err
	}
	if done == 0 {
		return noLonger()
	}

	return nil
}

func noLonger() error {
	return api.Fail(http.StatusConflict, api.LakePlanOver, "This plan is not waiting any more: it was decided, or its time is over.")
}

func anotherPlan() error {
	return api.Fail(http.StatusConflict, api.LakePlanChanged, "The plan is not the one that you saw: something changed since. Read it again before you approve it.")
}

// PlansAround has what a list of plans says of others: people and tables.
func PlansAround(ctx context.Context, plans []models.TransformPlan) (people, tables map[int64]string, err error) {
	people, tables = map[int64]string{}, map[int64]string{}
	var ids, made []int64
	for i := range plans {
		for _, id := range []*int64{plans[i].ProposedBy, plans[i].DecidedBy} {
			if id != nil {
				ids = append(ids, *id)
			}
		}
		if plans[i].TransformID != nil {
			made = append(made, *plans[i].TransformID)
		}
	}
	users, err := model.Query[models.User]().WhereIn("id", ids).Get(ctx)
	if err != nil {
		return nil, nil, err
	}
	for i := range users {
		people[users[i].ID] = users[i].Name
	}
	found, err := tenant.Query[models.Transform](ctx).WhereIn("id", made).Get(ctx)
	for i := range found {
		tables[found[i].ID] = found[i].ULID
	}

	return people, tables, err
}
