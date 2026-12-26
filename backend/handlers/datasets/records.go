package datasets

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"go.laravel.com/web"
	"golang.org/x/sync/errgroup"

	"app/api"
	"app/boards"
	"app/content"
	enginemodel "app/engine/model"
	"app/engine/sqlgen"
	"app/input"
	"app/models"
	"app/permissions"
	"app/semantic"
	"app/sources"
)

const (
	// Whoever types in a search does not wait for a slow database.
	recordsPatience = 3 * time.Second
	recordsPerModel = 5
	recordsModels   = 10
	recordsAtOnce   = 3
	shortestRecord  = 3
)

type records struct {
	Dataset struct {
		ULID string `json:"ulid"`
		Name string `json:"name"`
	} `json:"dataset"`
	Field  string `json:"field"`
	Label  string `json:"label"`
	Values []any  `json:"values"`
}

// Records looks for a text in the rows of the models that were marked for it, with the rows
// that the member may read.
func Records(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	if data, err = data.Validate(r, input.F("q", "required|string|max:120"), input.F("verified", "sometimes|boolean")); err != nil {
		return web.Fail(err)
	}
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	term := strings.TrimSpace(data.String("q"))
	var marked []models.Dataset
	if utf8.RuneCountInString(term) >= shortestRecord {
		query := content.Query[models.Dataset](r, may).WhereNotNull("search_field")
		if data.Bool("verified") {
			query = content.Verified(query)
		}
		if marked, err = query.OrderBy("name").OrderBy("id").Limit(recordsModels).Get(r); err != nil {
			return web.Fail(err)
		}
	}
	scopes, err := semantic.Scopes(r, marked...)
	if err != nil {
		return web.Fail(err)
	}

	found, late := make([]*records, len(marked)), make([]bool, len(marked))
	limited, cancel := context.WithTimeout(r, recordsPatience)
	defer cancel()
	var group errgroup.Group
	group.SetLimit(recordsAtOnce)
	for i := range marked {
		dataset := &marked[i]
		m, err := semantic.Open(dataset)
		if err != nil {
			continue
		}
		field := searched(m, scopes[dataset.DataSourceID], dataset)
		if field == nil {
			continue
		}
		group.Go(func() error {
			_, answer, err := ask(limited, dataset, boards.ValuesOf(m, field.Name, term), nil, recordsPerModel, sources.Keep{For: fieldValuesAge})
			if refused, ok := errors.AsType[*api.Error](err); ok && refused.Code == api.CustomerWithoutDatabase {
				return nil // there is nothing of this customer to look in, now or later
			}
			if err != nil {
				// The others still have something to show.
				late[i] = true
				slog.WarnContext(r, "the records of a model were not searched", "dataset", dataset.ID, "error", err)

				return nil
			}
			if len(answer.Rows) == 0 {
				return nil
			}
			one := &records{Field: field.Name, Label: field.Label}
			one.Dataset.ULID, one.Dataset.Name = dataset.ULID, dataset.Name
			for _, row := range answer.Rows {
				one.Values = append(one.Values, row[0])
			}
			found[i] = one

			return nil
		})
	}
	if err := group.Wait(); err != nil {
		return web.Fail(err)
	}

	shown, whole := []*records{}, true
	for i := range found {
		if found[i] != nil {
			shown = append(shown, found[i])
		}
		whole = whole && !late[i]
	}

	return api.WithMeta(shown, struct {
		Whole bool `json:"whole"` // every model answered in time
	}{whole})
}

// searched is the field whose values the member finds in a search, nil for none. It may be gone
// from the model since it was marked.
func searched(m *sqlgen.Model, scope *sqlgen.RowScope, dataset *models.Dataset) *enginemodel.Field {
	if dataset.SearchField == nil || m.Closed(scope) != nil {
		return nil
	}
	if field := m.For(scope).Field(*dataset.SearchField); field != nil && field.Type == enginemodel.String {
		return field
	}

	return nil
}

func mustBeText(ctx context.Context, dataset *models.Dataset) error {
	m, err := semantic.Open(dataset)
	if err != nil {
		return err
	}
	scopes, err := semantic.Scopes(ctx, *dataset)
	if err != nil {
		return err
	}
	if searched(m, scopes[dataset.DataSourceID], dataset) == nil {
		return api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "The field to search by has to be a text of the model.",
			map[string]string{"field": "searchField", "reason": "unknown_field"})
	}

	return nil
}
