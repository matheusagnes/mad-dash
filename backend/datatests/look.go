package datatests

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"net/http"
	"slices"
	"strconv"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/queue"

	"app/api"
	"app/appearance"
	"app/engine/failure"
	"app/keepers"
	"app/mails"
	"app/models"
	"app/services"
	"app/tenant"
)

// Start looks at a test because somebody asked. The others are told too when it begins to fail: at its
// hour it would not be news any more, and nobody would hear of it.
func Start(ctx context.Context, dataset *models.Dataset, test *models.DataTest) error {
	began, err := look(ctx, dataset, test)
	if err != nil || !began {
		return err
	}
	if err := tell(ctx, dataset, []models.DataTest{*test}); err != nil {
		slog.ErrorContext(ctx, "Nobody was told of the test of a model that failed.", "test", test.ULID, "error", err)
	}

	return nil
}

// look reads the number of a test now, writes down whether it is the expected one, and says whether it
// began to fail.
func look(ctx context.Context, dataset *models.Dataset, test *models.DataTest) (bool, error) {
	before := test.Status
	source, err := sourceOf(ctx, dataset)
	var value *float64
	if err == nil {
		value, err = read(ctx, dataset, source, test)
	}
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	found := db.Values{"status": models.TestPassed, "value": value, "error": nil, "checked_at": date.Now(ctx), "updated_at": tenant.SameMoment}
	switch {
	case err != nil:
		slog.WarnContext(ctx, "A test of a model had no answer.", "test", test.ULID, "error", err)
		found["status"], found["error"] = models.TestFailed, new(reasonOf(err))
	case value == nil || !(math.Abs(*value) < 1e14): // the column has room for no more
		found["status"], found["value"], found["error"] = models.TestFailed, nil, new(api.DataTestNoNumber)
	case test.Least != nil && *value < *test.Least, test.Most != nil && *value > *test.Most:
		found["status"] = models.TestBroken
	}

	if err := model.Update(ctx, test, found); err != nil {
		return false, err
	}

	return *test.Status != models.TestPassed && (before == nil || *before == models.TestPassed), nil
}

func reasonOf(err error) string {
	if refused, ok := errors.AsType[*failure.Error](err); ok {
		return refused.Code
	}
	if refused, ok := errors.AsType[*api.Error](err); ok {
		if refused.Code == api.DataTestInvalid || refused.Status == http.StatusForbidden {
			return api.DataTestNoSource
		}

		return refused.Code
	}

	return api.InternalUnexpected
}

// Tick puts in the queue the models that have a test whose time has come.
func Tick(ctx context.Context) error {
	due, err := tenant.Unscoped[models.DataTest]("the times are of the whole installation, and each model is looked at in its organization").
		Where("next_at", "<=", date.Now(ctx)).
		WhereExists(db.Table("datasets").WhereColumn("datasets.id", "=", "data_tests.dataset_id").WhereColumn("datasets.organization_id", "=", "data_tests.organization_id").WhereNull("datasets.deleted_at")).
		OrderBy("next_at").Limit(1000).Pluck[int64](ctx, "dataset_id")
	if err != nil {
		return err
	}
	slices.Sort(due)
	var failed []error
	for _, id := range slices.Compact(due) {
		_, err := queue.Dispatch(ctx, Check{id})
		failed = append(failed, err)
	}

	return errors.Join(failed...)
}

// Check looks at the tests of a model whose time has come, and tells once about the ones that began to
// fail.
type Check struct{ DatasetID int64 }

func (Check) JobName() string    { return "datatests.check" }
func (c Check) UniqueID() string { return strconv.FormatInt(c.DatasetID, 10) }
func (Check) JobOptions() queue.Options {
	return queue.Options{Timeout: 10 * time.Minute, UniqueFor: time.Hour}
}

func (c Check) Handle(ctx context.Context) error {
	dataset, err := tenant.Unscoped[models.Dataset]("a job only knows the id, and works in the organization of the row").WhereEq("id", c.DatasetID).First(ctx)
	if err != nil {
		return ignoreMissing(err) // it went to the trash
	}
	organization, err := model.Query[models.Organization]().WhereEq("id", dataset.OrganizationID).WhereNull("deleted_at").First(ctx)
	if err != nil {
		return ignoreMissing(err)
	}
	ctx = tenant.WithMembership(ctx, &models.Membership{OrganizationID: organization.ID, Organization: &organization, Role: models.Admin})

	now := date.Now(ctx)
	due, err := tenant.Query[models.DataTest](ctx).WhereEq("dataset_id", dataset.ID).Where("next_at", "<=", now).OrderBy("id").Get(ctx)
	if err != nil {
		return err
	}
	var began []models.DataTest
	var failed []error
	for i := range due {
		test := &due[i]
		values := db.Values{"next_at": nil, "updated_at": tenant.SameMoment}
		if test.Rhythm != nil {
			if next, err := test.Rhythm.V.Next(now); err != nil {
				tenant.Unreadable(ctx, "rhythm", test.ID, err)
			} else {
				values["next_at"] = next
			}
		}
		// Somebody may have changed it, or deleted it, while the others were looked at.
		count, err := tenant.Query[models.DataTest](ctx).WhereEq("id", test.ID).WhereEq("next_at", test.NextAt).Update(ctx, values)
		if err != nil || count == 0 {
			failed = append(failed, err)
			continue
		}
		news, err := look(ctx, &dataset, test)
		if err != nil {
			failed = append(failed, err)
			continue
		}
		if news {
			began = append(began, *test)
		}
	}
	if len(began) > 0 {
		failed = append(failed, tell(ctx, &dataset, began))
	}

	return errors.Join(failed...)
}

func tell(ctx context.Context, dataset *models.Dataset, broken []models.DataTest) error {
	makers := make([]*int64, len(broken))
	for i := range broken {
		makers[i] = broken[i].CreatedBy
	}
	people, err := keepers.Of(ctx, makers)
	if err != nil {
		return err
	}
	brand, err := appearance.Mail(ctx, tenant.Organization(ctx), nil)
	if err != nil {
		return err
	}
	page := services.From(ctx).Settings.StudioURL + "/models/" + dataset.ULID + "/tests"
	for i := range people {
		names := make([]string, len(people[i].Of))
		for j, at := range people[i].Of {
			names[j] = broken[at].Name
		}
		if err := mails.TestsFailed(ctx, brand, &people[i].User, dataset.Name, names, page); err != nil {
			return err
		}
	}

	return nil
}

func ignoreMissing(err error) error {
	if db.IsNotFound(err) {
		return nil
	}

	return err
}
