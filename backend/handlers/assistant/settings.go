package assistant

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/web"

	"app/aikeys"
	"app/api"
	"app/appearance"
	"app/audit"
	"app/input"
	"app/models"
	"app/services"
	"app/tenant"
)

// Show is what whoever may use the assistant has to know of it before asking.
func Show(r *web.Request) *web.Response {
	of := tenant.Organization(r).Assistant()
	chosen, err := aikeys.ForMember(r, "", "")
	if missing, ok := errors.AsType[*api.Error](err); ok && missing.Code == api.AIKeyRequired {
		err = nil
	}
	var limit *aikeys.Limit
	shared := chosen != nil && chosen.Shared
	if err == nil && shared {
		limit, err = aikeys.Tightest(r, aikeys.Studio)
	}
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(struct {
		models.AssistantFace
		// Readable tells the person that administrators may read what they write from now on.
		Readable bool `json:"readable"`
		// SharedKey is for who asks with the account of the organization, which has limits.
		SharedKey bool `json:"sharedKey"`
		// Quota is of the limit that ends first, or null.
		Quota  *aikeys.Limit `json:"quota"`
		Period string        `json:"period"`
	}{of.Face(), of.ReadableSince != nil, shared, limit, aikeys.Month(r)})
}

type settings struct {
	Name                string                 `json:"name"`
	Icon                *string                `json:"icon"`
	Face                models.AssistantFace   `json:"face"`
	Instructions        string                 `json:"instructions"`
	VisitorInstructions string                 `json:"visitorInstructions"`
	SharesKey           bool                   `json:"sharesKey"`
	OnlyVerified        bool                   `json:"onlyVerified"`
	Readable            bool                   `json:"readable"`
	ReadableSince       *string                `json:"readableSince"`
	Limits              models.AssistantLimits `json:"limits"`
}

// The most that instructions may have, in letters. They go with every question.
const maxInstructions, maxVisitorInstructions = 4000, 2000

// configured also says what the installation decides.
func configured(r *web.Request, organization *models.Organization) *web.Response {
	of := organization.Assistant()
	shown := settings{
		Name: of.Name, Face: of.Face(), Instructions: of.Instructions, VisitorInstructions: of.VisitorInstructions,
		SharesKey: of.SharesKey, OnlyVerified: of.OnlyVerified, Readable: of.ReadableSince != nil, ReadableSince: api.Time(of.ReadableSince), Limits: of.Limits,
	}
	if of.Icon != nil {
		shown.Icon = &of.Icon.ULID
	}

	return api.WithMeta(shown, struct {
		Instructions        int   `json:"maxInstructions"`
		VisitorInstructions int   `json:"maxVisitorInstructions"`
		Visitors            int64 `json:"installationMonthly"` // for embeds and links together, or 0
		Embed               bool  `json:"visitorsMayAsk"`
	}{maxInstructions, maxVisitorInstructions, services.From(r).Settings.AI.Visitors.Monthly, services.From(r).Settings.Embed.AI})
}

func ShowSettings(r *web.Request) *web.Response { return configured(r, tenant.Organization(r)) }

// UpdateSettings changes only what was sent. Null is the one of the product, or no limit.
func UpdateSettings(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	monthly := "sometimes|nullable|integer|min:0|max:1000000"
	data, err = data.Validate(r,
		input.F("name", "sometimes|nullable|string|max:40", input.Matching(input.OneLine)),
		input.F("icon", "sometimes|nullable|string|max:26"),
		input.F("instructions", "sometimes|nullable|string|max:4000"),
		input.F("visitorInstructions", "sometimes|nullable|string|max:2000"),
		input.F("sharesKey", "sometimes|boolean"),
		input.F("readable", "sometimes|boolean"),
		input.F("onlyVerified", "sometimes|boolean"),
		input.F("limits", "sometimes|nullable|array:person,studio,embed,link,digest"),
		input.F("limits.person", monthly), input.F("limits.studio", monthly), input.F("limits.embed", monthly),
		input.F("limits.link", monthly), input.F("limits.digest", monthly),
	)
	if err != nil {
		return web.Fail(err)
	}
	organization, err := appearance.Change(r, func(ctx context.Context, organization *models.Organization) error {
		of := organization.Assistant()
		var parts []string
		for name, text := range map[string]*string{
			"name": &of.Name, "instructions": &of.Instructions, "visitorInstructions": &of.VisitorInstructions,
		} {
			if sent := strings.TrimSpace(data.String(name)); data.Has(name) && sent != *text {
				*text, parts = sent, append(parts, name)
			}
		}
		if data.Has("icon") {
			icon, err := appearance.File(ctx, "icon", data.String("icon"))
			if err != nil {
				return err
			}
			if (icon == nil) != (of.Icon == nil) || icon != nil && icon.ULID != of.Icon.ULID {
				of.Icon, parts = icon, append(parts, "icon")
			}
		}
		if data.Has("sharesKey") && data.Bool("sharesKey") != of.SharesKey {
			of.SharesKey, parts = data.Bool("sharesKey"), append(parts, "sharesKey")
		}
		if data.Has("onlyVerified") && data.Bool("onlyVerified") != of.OnlyVerified {
			of.OnlyVerified, parts = data.Bool("onlyVerified"), append(parts, "onlyVerified")
		}
		if data.Has("readable") && data.Bool("readable") != (of.ReadableSince != nil) {
			// Only from now on: nobody was told about what is there.
			of.ReadableSince, parts = nil, append(parts, "readable")
			if data.Bool("readable") {
				of.ReadableSince = new(date.Now(ctx).UTC().Truncate(time.Second))
			}
		}
		if data.Has("limits") {
			limits := models.AssistantLimits{
				Person: data.IntOrNil("limits.person"), Studio: data.IntOrNil("limits.studio"), Embed: data.IntOrNil("limits.embed"),
				Link: data.IntOrNil("limits.link"), Digest: data.IntOrNil("limits.digest"),
			}
			if !limits.Same(of.Limits) {
				of.Limits, parts = limits, append(parts, "limits")
			}
		}
		if len(parts) == 0 {
			return nil
		}
		if err := organization.Instruct(of); err != nil {
			return err
		}
		slices.Sort(parts)

		return audit.Record(ctx, models.AssistantChanged, audit.OfOrganization(ctx), audit.Details{"changed": parts, "readable": of.ReadableSince != nil})
	})
	if err != nil {
		return web.Fail(err)
	}

	return configured(r, organization)
}
