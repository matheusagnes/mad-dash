package transforms

import (
	"context"

	"app/engine/flow"
	"app/engine/result"
	"app/models"
	"app/permissions"
	"app/services"
	"app/sources"
)

const previewRows = 50

// Preview gives the first rows of a block.
func Preview(ctx context.Context, source *models.DataSource, blocks *flow.Flow, id string) (*sources.Answer, error) {
	part, err := blocks.Until(id)
	if err != nil {
		return nil, err
	}
	sql, err := flow.Write(part)
	if err != nil {
		return nil, err
	}

	return ask(ctx, source, sql, previewRows)
}

// Counted are the rows that go in and out of a block.
type Counted struct {
	In  []CountedIn `json:"in"`
	Out int64       `json:"out"`
	// Repeated is how many keys of a join are more than once on its second side.
	Repeated *int64 `json:"repeated"`
}

type CountedIn struct {
	Block string `json:"block"`
	Rows  int64  `json:"rows"`
}

// Count reads all the rows that a block is made of. It is asked for apart, because that may take long.
func Count(ctx context.Context, source *models.DataSource, blocks *flow.Flow, id string) (*Counted, error) {
	counting, err := flow.Count(blocks, id)
	if err != nil {
		return nil, err
	}
	answer, err := ask(ctx, source, counting.SQL, 1)
	if err != nil {
		return nil, err
	}
	counted := &Counted{In: []CountedIn{}}
	for i, value := range answer.Rows[0] {
		number, _ := result.Float(value)
		switch rows := int64(number); {
		case i < len(counting.In):
			counted.In = append(counted.In, CountedIn{counting.In[i], rows})
		case i == len(counting.In):
			counted.Out = rows
		default:
			counted.Repeated = &rows
		}
	}

	return counted, nil
}

func ask(ctx context.Context, source *models.DataSource, sql string, limit int) (*sources.Answer, error) {
	if err := permissions.MayAsk(ctx, source.ID, true); err != nil {
		return nil, err
	}

	return services.From(ctx).Databases.Ask(ctx, source, sources.Question{SQL: sql, Options: sources.Clock(ctx), Limit: limit}, sources.Origin{Name: origin}, sources.Keep{})
}
