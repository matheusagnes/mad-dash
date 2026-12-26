package overview

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strconv"
	"sync"
	"time"

	"app/api"
	"app/boards"
	"app/content"
	"app/customers"
	"app/engine/model"
	"app/models"
	"app/permissions"
	"app/semantic"
	"app/solutions"
	"app/tenant"
)

// atOnce is how many questions one overview asks at the same time. The limits of each data source
// are over it.
const atOnce = 4

// place is a reading of an indicator of a customer.
type place struct {
	customer int64
	key      string
	reading  int
}

type answer struct {
	name        string // of the model
	now, before boards.Number
	failed      bool
}

type answers map[place]answer

// ask is one question: some metrics of one model, for one customer.
type ask struct {
	customer *models.Customer
	dataset  *models.Dataset
	source   *models.DataSource
	field    string
	by       string
	metrics  []string
	places   map[string][]place // by metric
}

func readAll(ctx context.Context, may *permissions.Permissions, indicators []models.Indicator, of []models.Customer, today time.Time, days int) (answers, error) {
	asks, err := plan(ctx, may, indicators, of)
	if err != nil {
		return nil, err
	}
	now, before := Periods(today, days)
	read := answers{}
	var lock sync.Mutex
	var group sync.WaitGroup
	free := make(chan struct{}, atOnce)
	for _, one := range asks {
		free <- struct{}{}
		group.Go(func() {
			defer func() { <-free }()
			latest, err := one.read(ctx, now)
			var earlier map[string]boards.Number
			if err == nil {
				earlier, err = one.read(ctx, before)
			}
			if refused, ok := errors.AsType[*api.Error](err); ok && refused.Code == api.CustomerWithoutDatabase {
				return
			}
			if err != nil && ctx.Err() == nil {
				slog.InfoContext(ctx, "a customer has no number in the overview", "customer", one.customer.ULID, "dataset", one.dataset.ULID, "error", err)
			}
			lock.Lock()
			defer lock.Unlock()
			for metric, places := range one.places {
				number, isKnown := latest[metric]
				for _, at := range places {
					switch {
					case err != nil:
						read[at] = answer{name: one.dataset.Name, failed: true}
					case isKnown:
						read[at] = answer{name: one.dataset.Name, now: number, before: earlier[metric]}
					}
				}
			}
		})
	}
	group.Wait()

	return read, ctx.Err()
}

func (a *ask) read(ctx context.Context, span Span) (map[string]boards.Number, error) {
	filters := []model.Filter{{Field: a.field, Op: ">=", Value: span.From}, {Field: a.field, Op: "<=", Value: span.To}}
	if a.by != "" {
		code, err := a.code()
		if err != nil || code == nil {
			return nil, err
		}
		filters = append(filters, model.Filter{Field: a.by, Op: "=", Value: code})
	}
	if a.source.PerCustomer {
		ctx = tenant.WithDatabaseOf(ctx, a.customer.ID)
	}

	return boards.Numbers(ctx, a.dataset, a.source, a.metrics, filters)
}

// code is how the rows of a customer say whose they are, or nil when no row can have it.
func (a *ask) code() (any, error) {
	m, err := semantic.Open(a.dataset)
	if err != nil {
		return nil, err
	}
	field := m.Field(a.by)
	if field == nil {
		return nil, nil
	}
	if field.Type != model.Number {
		return *a.customer.Code, nil
	}
	if number, err := strconv.ParseFloat(*a.customer.Code, 64); err == nil {
		return number, nil
	}

	return nil, nil
}

// plan finds which model has the numbers of each customer. What nobody can tell whose it is gives
// nothing, rather than the numbers of somebody else.
func plan(ctx context.Context, may *permissions.Permissions, indicators []models.Indicator, of []models.Customer) ([]*ask, error) {
	known, err := findModels(ctx, may, indicators, of)
	if err != nil {
		return nil, err
	}
	asks := []*ask{}
	for i := range of {
		customer := &of[i]
		for _, one := range indicators {
			for n, reading := range one.Readings {
				dataset, by := known.of(customer, reading)
				if dataset == nil {
					continue
				}
				at := slices.IndexFunc(asks, func(a *ask) bool {
					return a.customer == customer && a.dataset == dataset && a.field == reading.Field && a.by == by
				})
				if at < 0 {
					at = len(asks)
					asks = append(asks, &ask{
						customer: customer, dataset: dataset, source: known.sources[dataset.DataSourceID], field: reading.Field, by: by, places: map[string][]place{},
					})
				}
				if !slices.Contains(asks[at].metrics, reading.Metric) {
					asks[at].metrics = append(asks[at].metrics, reading.Metric)
				}
				asks[at].places[reading.Metric] = append(asks[at].places[reading.Metric], place{customer.ID, one.Key, n})
			}
		}
	}

	return asks, nil
}

// known is what the readings are about.
type known struct {
	all     map[string]*models.Dataset // of the organization, by ULID
	visible map[string]bool            // to the reader
	sources map[int64]*models.DataSource
	owners  map[int64]*int64              // the customer of each collection
	copies  map[int64][]map[string]string // the models that the templates made for a customer
}

func findModels(ctx context.Context, may *permissions.Permissions, indicators []models.Indicator, of []models.Customer) (*known, error) {
	k := &known{map[string]*models.Dataset{}, map[string]bool{}, map[int64]*models.DataSource{}, map[int64]*int64{}, map[int64][]map[string]string{}}
	ids := make([]int64, len(of))
	for i, one := range of {
		ids[i] = one.ID
	}
	copies, err := tenant.Query[models.TemplateCopy](ctx).WhereIn("customer_id", ids).Get(ctx)
	if err != nil {
		return nil, err
	}
	keys := make([]string, len(copies))
	for i, one := range copies {
		keys[i] = one.Key
	}
	made, err := solutions.ModelsOf(ctx, keys)
	if err != nil {
		return nil, err
	}
	ulids := []string{}
	for _, one := range indicators {
		for _, reading := range one.Readings {
			ulids = append(ulids, reading.Dataset)
		}
	}
	for _, one := range copies {
		if found := made[one.Key]; found != nil {
			k.copies[one.CustomerID] = append(k.copies[one.CustomerID], found)
			for _, ulid := range found {
				ulids = append(ulids, ulid)
			}
		}
	}
	datasets, err := tenant.Query[models.Dataset](ctx).WhereIn("ulid", ulids).Get(ctx)
	if err != nil {
		return nil, err
	}
	seen, err := content.Query[models.Dataset](ctx, may).WhereIn("ulid", ulids).Pluck[string](ctx, "ulid")
	if err != nil {
		return nil, err
	}
	for _, ulid := range seen {
		k.visible[ulid] = true
	}
	var sources, collections []int64
	for i := range datasets {
		k.all[datasets[i].ULID] = &datasets[i]
		sources = append(sources, datasets[i].DataSourceID)
		if datasets[i].CollectionID != nil {
			collections = append(collections, *datasets[i].CollectionID)
		}
	}
	connections, err := tenant.Query[models.DataSource](ctx).WhereIn("id", sources).Get(ctx)
	if err != nil {
		return nil, err
	}
	for i := range connections {
		k.sources[connections[i].ID] = &connections[i]
	}
	folders, err := tenant.Query[models.Collection](ctx).WhereIn("id", collections).Get(ctx)
	if err != nil {
		return nil, err
	}
	for _, folder := range folders {
		k.owners[folder.ID] = folder.CustomerID
	}

	return k, nil
}

// owner is whose a model is, by where it is or by what it reads. Nil is of the organization.
func (k *known) owner(dataset *models.Dataset) *int64 {
	if dataset.CollectionID != nil {
		if owner := k.owners[*dataset.CollectionID]; owner != nil {
			return owner
		}
	}
	if source := k.sources[dataset.DataSourceID]; source != nil {
		return source.CustomerID
	}

	return nil
}

// of is the model with the numbers of a customer, and the field that tells which rows are its own
// when it has the ones of others too. It is nil when there is none, or the reader does not see it.
func (k *known) of(customer *models.Customer, reading models.Reading) (*models.Dataset, string) {
	dataset := k.all[reading.Dataset]
	if dataset == nil {
		return nil, ""
	}
	isTheirs := false
	for _, made := range k.copies[customer.ID] {
		if copied := k.all[made[solutions.ModelKey(dataset)]]; copied != nil && isOf(k.owner(copied), customer) {
			dataset, isTheirs = copied, true

			break
		}
	}
	if owner := k.owner(dataset); !isTheirs && owner != nil {
		if *owner != customer.ID {
			return nil, ""
		}
		isTheirs = true
	}
	source := k.sources[dataset.DataSourceID]
	if source == nil || !k.visible[dataset.ULID] {
		return nil, ""
	}
	// A model of the customer may still read a connection where the rows of others are.
	if source.PerCustomer || isOf(source.CustomerID, customer) || isTheirs && reading.By == "" {
		return dataset, ""
	}
	if reading.By == "" || customer.Code == nil {
		return nil, ""
	}

	return dataset, reading.By
}

func isOf(owner *int64, customer *models.Customer) bool { return owner != nil && *owner == customer.ID }

// TellsCustomers says whether a model by itself has the rows of one customer at a time.
func TellsCustomers(ctx context.Context, dataset *models.Dataset) (bool, error) {
	source, err := tenant.Query[models.DataSource](ctx).WhereEq("id", dataset.DataSourceID).First(ctx)
	if err != nil || source.PerCustomer || source.CustomerID != nil {
		return err == nil, err
	}
	if owner, err := customers.Of(ctx, dataset.CollectionID); err != nil || owner != nil {
		return err == nil, err
	}
	keys, err := tenant.Query[models.TemplateCopy](ctx).Pluck[string](ctx, "key")
	if err != nil {
		return false, err
	}
	made, err := solutions.ModelsOf(ctx, keys)
	for _, one := range made {
		if one[solutions.ModelKey(dataset)] != "" {
			return true, nil
		}
	}

	return false, err
}
