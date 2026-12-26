package transforms

import (
	"encoding/json/v2"
	"errors"
	"net/http"

	"go.laravel.com/web"

	"app/api"
	"app/engine/flow"
	"app/input"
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
	blocks, err := blocksOf(r)
	if err != nil {
		return web.Fail(err)
	}
	sql, err := flow.Write(blocks)
	if err != nil {
		return web.Fail(problemOf(err))
	}

	return api.OK(written{sql, append([]string{}, blocks.Loose()...)})
}

func blocksOf(r *web.Request) (*flow.Flow, error) {
	data, err := input.Read(r)
	if err != nil {
		return nil, err
	}
	if data, err = data.Validate(r, input.F("flow", "required|array")); err != nil {
		return nil, err
	}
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
