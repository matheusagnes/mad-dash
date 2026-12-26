package questions

import (
	"cmp"
	"context"
	"log/slog"
	"slices"
	"strings"

	"go.laravel.com/web"

	"app/api"
	"app/boards"
	"app/content"
	enginemodel "app/engine/model"
	"app/engine/sqlgen"
	"app/models"
	"app/permissions"
	"app/rowaccess"
	"app/semantic"
	"app/services"
	"app/tenant"
)

const maxSuggestions = 20

// suggestion is a join that somebody already said that makes sense, in the database or in a
// model.
type suggestion struct {
	Source sqlgen.Source  `json:"source"`
	Name   string         `json:"name"`
	On     []sqlgen.Match `json:"on"`
	// Repeats: a row of the question can match more than one of the source.
	Repeats bool `json:"repeats"`
}

// relation says that some columns of two tables hold the same thing.
type relation struct {
	left, right string // the tables
	pairs       [][2]string
	// Whether more than one row of each can match one of the other.
	leftMany, rightMany bool
}

// place is a column of a table.
type place struct{ table, column string }

// Joins suggests what to join to a model or a table, from the foreign keys of the database and
// from the joins of the models. A saved question answers with columns of its own, which no
// relation is about.
func Joins(r *web.Request) *web.Response {
	source, named, may, err := read(r)
	if err != nil {
		return web.Fail(err)
	}
	found := []suggestion{}
	if named.Widget == "" {
		if found, err = suggest(r, may, source, named); err != nil {
			return web.Fail(err)
		}
	}

	return api.OK(found)
}

func suggest(ctx context.Context, may *permissions.Permissions, source *models.DataSource, named sqlgen.Source) ([]suggestion, error) {
	known, err := rowaccess.Known(ctx, *source)
	if err != nil {
		return nil, err
	}
	rows := known[source.ID]
	datasets, err := content.Query[models.Dataset](ctx, may).WhereEq("data_source_id", source.ID).OrderBy("name").OrderBy("id").Get(ctx)
	if err != nil {
		return nil, err
	}

	type candidate struct {
		source sqlgen.Source
		name   string
		table  string // the one that its rows are of
		fields map[place]string
	}
	var candidates []candidate
	var relations []relation
	var left map[place]string
	for i := range datasets {
		dataset := &datasets[i]
		m, err := semantic.Open(dataset)
		if err != nil {
			tenant.Unreadable(ctx, "model", dataset.ID, err)

			continue
		}
		visible, whole := semantic.Known(m, rows)
		definition := m.Definition()
		if whole {
			relations = append(relations, relationsOf(&definition)...)
		}
		fields := fieldsOf(&definition, visible.Fields)
		if dataset.ULID == named.Model {
			left = fields

			continue
		}
		if !definition.IsSQL() {
			candidates = append(candidates, candidate{sqlgen.Source{Model: dataset.ULID}, dataset.Name, tableOf(&definition, definition.Primary), fields})
		}
	}

	schema, err := services.From(ctx).Databases.Schema(ctx, source, false)
	if err != nil {
		// The models still tell of theirs.
		slog.WarnContext(ctx, "The foreign keys of a database cannot be read.", "source", source.ULID, "error", err)
	} else {
		for _, table := range schema.Tables {
			for _, column := range table.Columns {
				if to := column.References; to != nil {
					relations = append(relations, relation{
						left: strings.ToLower(table.Name), right: strings.ToLower(to.Table),
						pairs: [][2]string{{column.Name, to.Column}}, leftMany: true,
					})
				}
			}
		}
	}
	if named.Table != "" {
		_, m, err := boards.Describe(ctx, may, source, named)
		if err != nil {
			return nil, err
		}
		definition := m.Definition()
		left = fieldsOf(&definition, definition.Fields)
	}
	if schema != nil && tenant.Role(ctx).Includes(models.Editor) {
		for _, table := range schema.Tables {
			if table.Name == named.Table || !rows.Shows(table.Name) {
				continue
			}
			fields := map[place]string{}
			for _, column := range table.Columns {
				if enginemodel.IsIdentifier(column.Name) && rows.ShowsColumn(table.Name, column.Name) {
					fields[place{strings.ToLower(table.Name), column.Name}] = column.Name
				}
			}
			candidates = append(candidates, candidate{sqlgen.Source{Table: table.Name}, table.Name, strings.ToLower(table.Name), fields})
		}
	}

	found := []suggestion{}
	for _, one := range candidates {
		for _, relation := range relations {
			for _, r := range []relation{relation, relation.turned()} {
				if r.right != one.table || len(found) == maxSuggestions {
					continue
				}
				on := r.match(left, one.fields)
				if on == nil || slices.ContainsFunc(found, func(s suggestion) bool { return s.Source == one.source && slices.Equal(s.On, on) }) {
					continue
				}
				found = append(found, suggestion{one.source, one.name, on, r.rightMany})
			}
		}
	}

	return found, nil
}

func (r relation) turned() relation {
	turned := relation{left: r.right, right: r.left, leftMany: r.rightMany, rightMany: r.leftMany}
	for _, pair := range r.pairs {
		turned.pairs = append(turned.pairs, [2]string{pair[1], pair[0]})
	}

	return turned
}

// match writes the conditions with the names of the fields, or gives nil when some column of the
// relation is not a field.
func (r relation) match(left, right map[place]string) []sqlgen.Match {
	var on []sqlgen.Match
	for _, pair := range r.pairs {
		a, b := left[place{r.left, pair[0]}], right[place{r.right, pair[1]}]
		if a == "" || b == "" {
			return nil
		}
		on = append(on, sqlgen.Match{Left: a, Op: "=", Right: b})
	}

	return on
}

// tableOf is the name of a table of a model, as the database lists it.
func tableOf(definition *enginemodel.Definition, alias string) string {
	for _, table := range definition.Tables {
		if table.Alias == alias {
			return strings.ToLower(strings.TrimPrefix(table.Schema+"."+table.Name, "."))
		}
	}

	return ""
}

// fieldsOf are the names of the fields that are a column as it is.
func fieldsOf(definition *enginemodel.Definition, visible []enginemodel.Field) map[place]string {
	fields := map[place]string{}
	if definition.IsSQL() {
		return fields
	}
	for _, field := range visible {
		at := place{tableOf(definition, cmp.Or(field.Table, definition.Primary)), field.Column}
		if field.Column != "" && fields[at] == "" {
			fields[at] = field.Name
		}
	}

	return fields
}

// relationsOf are the joins of a model.
func relationsOf(definition *enginemodel.Definition) []relation {
	var relations []relation
	for _, join := range definition.Joins {
		one := relation{
			left: tableOf(definition, join.Left), right: tableOf(definition, join.Right), rightMany: join.Cardinality == enginemodel.Many, leftMany: true,
		}
		for _, pair := range join.On {
			one.pairs = append(one.pairs, [2]string{pair.Left, pair.Right})
		}
		if len(one.pairs) > 0 {
			relations = append(relations, one)
		}
	}

	return relations
}
