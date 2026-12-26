package llm

import (
	"context"
	"encoding/json/v2"
	"net/http"
	"time"
)

// maxModels is far more than any provider has.
const maxModels = 2000

// Models are the ones the key can use.
func (c *Client) Models(asked context.Context, provider *Provider, key string) ([]Model, error) {
	if provider.Known != nil {
		return provider.Known, nil
	}
	ctx, cancel := context.WithTimeout(asked, 10*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, provider.Address+"/models", nil)
	if err != nil {
		return nil, &Error{provider.Name, Unavailable, 0}
	}
	request.Header.Set("Accept", "application/json")
	response, err := c.send(request, key)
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
			Top     struct {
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
		model := Model{m.ID, m.Name, m.Context}
		if model.Label == "" {
			model.Label = m.ID
		}
		if model.Context == 0 {
			model.Context = m.Top.Context
		}
		models = append(models, model)
	}

	return models, nil
}
