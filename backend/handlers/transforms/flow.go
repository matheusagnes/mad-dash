package transforms

import (
	"encoding/json/v2"
	"errors"
	"net/http"

	"go.laravel.com/web"

	"app/api"
	"app/engine/flow"
	"app/input"
	"app/models"
	"app/permissions"
	"app/sources"
	"app/transforms"
)

// Flow shows a query as the blocks that it is made of.
func Flow(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	if data, err = data.Validate(r, input.F("sql", "present|nullable|string|max:65535")); err != nil {
		return web.Fail(err)
	}

	return api.OK(flow.Read(data.String("sql")))
}

type written struct {
	SQL string `json:"sql"`
	// Loose are the blocks that the table is not made of.
	Loose []string `json:"loose"`
}

// Written gives the query of some blocks. Nothing is kept: the table is saved with it, as with one that
// somebody typed.
func Written(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	if data, err = data.Validate(r, input.F("flow", "required|array")); err != nil {
		return web.Fail(err)
	}
	blocks, err := blocksOf(data)
	if err != nil {
		return web.Fail(err)
	}
	sql, err := flow.Write(blocks)
	if err != nil {
		return web.Fail(problemOf(err))
	}

	return api.OK(written{sql, append([]string{}, blocks.Loose()...)})
}

func blocksOf(data input.Data) (*flow.Flow, error) {
	sent, _ := data.Get("flow")
	text, err := json.Marshal(sent)
	if err != nil {
		return nil, err
	}
	blocks := &flow.Flow{}
	if err := json.Unmarshal(text, blocks); err != nil {
		return nil, api.Fail(http.StatusUnprocessableEntity, api.TransformInvalid, "These are not the blocks of a table.", map[string]string{"field": "flow", "reason": "shape"})
	}

	return blocks, nil
}

func problemOf(err error) error {
	problem, ok := errors.AsType[*flow.Problem](err)
	if !ok {
		return err
	}

	return api.Fail(http.StatusUnprocessableEntity, api.TransformInvalid, problem.Message,
		map[string]string{"field": "flow", "reason": problem.Reason, "block": problem.Block})
}

// Preview shows the first rows of a block, to who may make tables of all that is in the lake.
func Preview(r *web.Request) *web.Response {
	return ofBlock(r, func(source *models.DataSource, blocks *flow.Flow, id string) (any, error) {
		answer, err := transforms.Preview(r, source, blocks, id)
		if err != nil {
			return nil, err
		}

		return struct {
			Columns   []sources.Column `json:"columns"`
			Rows      [][]any          `json:"rows"`
			RowCount  int              `json:"rowCount"`
			ExecMS    int64            `json:"execMs"`
			Truncated bool             `json:"truncated"`
		}{answer.Columns, answer.Rows, len(answer.Rows), answer.Took.Milliseconds(), answer.Truncated}, nil
	})
}

// Counts tells how many rows go in and out of a block. It reads all of them.
func Counts(r *web.Request) *web.Response {
	return ofBlock(r, func(source *models.DataSource, blocks *flow.Flow, id string) (any, error) {
		return transforms.Count(r, source, blocks, id)
	})
}

func ofBlock(r *web.Request, do func(*models.DataSource, *flow.Flow, string) (any, error)) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r, input.F("dataSourceUlid", "required|string|max:26"), input.F("flow", "required|array"), input.F("block", "required|string|max:63"))
	if err != nil {
		return web.Fail(err)
	}
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	source, err := transforms.Source(r, may, data.String("dataSourceUlid"))
	if err != nil {
		return web.Fail(err)
	}
	blocks, err := blocksOf(data)
	if err != nil {
		return web.Fail(err)
	}
	found, err := do(source, blocks, data.String("block"))
	if err != nil {
		return web.Fail(problemOf(err))
	}

	return api.OK(found)
}
