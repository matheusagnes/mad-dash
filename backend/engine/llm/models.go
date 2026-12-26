package llm

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"net/http"
	"time"
)

// maxModels is far more than any provider has.
const maxModels = 2000

// Models are the ones the key can use.
func (c *Client) Models(asked context.Context, provider *Provider, key string) ([]Model, error) {
	if provider.Known != nil || provider.Typed {
		return append([]Model{}, provider.Known...), nil
	}
	ctx, cancel := context.WithTimeout(asked, 10*time.Second)
	defer cancel()
	address := provider.Address + "/models"
	if provider.Name == Anthropic {
		address += "?limit=1000" // it gives 20
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, &Error{provider.Name, Unavailable, 0}
	}
	request.Header.Set("Accept", "application/json")
	response, err := c.send(request, provider, key)
	if err != nil {
		return nil, provider.lost(asked, ctx, err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, provider.refused(response.StatusCode)
	}

	var listed struct {
		Data []struct {
			ID      string `json:"id"`
			Name    string `json:"name"`
			Context int64  `json:"context_length"`
			// These two are of Anthropic.
			Shown string `json:"display_name"`
			Input int64  `json:"max_input_tokens"`
			Top   struct {
				Context int64 `json:"context_length"`
			} `json:"top_provider"`
		} `json:"data"`
	}
	if err := json.UnmarshalRead(response.Body, &listed); err != nil {
		return nil, provider.lost(asked, ctx, err)
	}
	models := []Model{}
	for _, m := range listed.Data {
		if m.ID == "" || len(models) == maxModels {
			continue
		}
		models = append(models, Model{m.ID, cmp.Or(m.Name, m.Shown, m.ID), cmp.Or(m.Context, m.Input, m.Top.Context)})
	}

	return models, nil
}
