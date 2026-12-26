package social

import (
	"context"
	"net/url"
	"strings"
	"time"

	"app/engine/connector"
)

const (
	businessAccounts  = "https://mybusinessaccountmanagement.googleapis.com/v1"
	businessLocations = "https://mybusinessbusinessinformation.googleapis.com/v1"
	businessPosts     = "https://mybusiness.googleapis.com/v4"
)

// business publishes at the profile that a place has in the search and in the maps of Google.
var business = &Network{
	Name: "google_business", Title: "Google Business Profile", Docs: "https://developers.google.com/my-business/content/posts-data",
	Login: connector.GoogleLogin(googleApp, "https://www.googleapis.com/auth/business.manage"),
	Limit: minute, Approval: true,
	Fields: []Field{
		{Name: "button", Kind: ChoiceField, Choices: []string{"BOOK", "ORDER", "SHOP", "LEARN_MORE", "SIGN_UP", "CALL"}}, {Name: "link", Kind: LinkField},
	},
	Rules: []Rules{{Kind: Feed, Unit: Letters, NeedsText: true, Most: 1, Fetches: true, Image: &Limits{Width: 250, Height: 250}}},
	also: func(p *Post) []Problem {
		button, link := p.Options["button"], p.Options["link"]
		switch {
		case button != "" && button != "CALL" && link == "":
			return []Problem{{Field: "link", Code: "required"}}
		case link != "" && (button == "" || button == "CALL"):
			return []Problem{{Field: "link", Code: "button"}}
		}

		return nil
	},
	who: func(ctx context.Context, s *connector.Session) (*connector.Identity, error) {
		return connector.GoogleIdentity(ctx, s)
	},
	profiles: func(ctx context.Context, s *connector.Session) ([]Profile, error) {
		paging := connector.Paging{Kind: connector.ByCursor, Param: "pageToken", Next: "nextPageToken", SizeParam: "pageSize", Size: 20}
		var owners []string
		_, err := s.Each(ctx, &connector.Call{URL: s.Base(businessAccounts) + "/accounts", Sign: s.Bearer}, "accounts", paging, "", func(_ any, records []any) (bool, error) {
			for _, one := range records {
				owners = append(owners, at("name")(one))
			}

			return true, nil
		})
		if err != nil {
			return nil, err
		}
		paging.Size = 100
		var places []Profile
		seen := map[string]bool{}
		for _, owner := range owners {
			call := &connector.Call{URL: s.Base(businessLocations) + "/" + owner + "/locations", Query: url.Values{"readMask": {"name,title,storefrontAddress"}}, Sign: s.Bearer}
			_, err := s.Each(ctx, call, "locations", paging, "", func(_ any, records []any) (bool, error) {
				for _, one := range records {
					place := at("name")(one)
					if seen[place] {
						continue // it comes by the person and by the group
					}
					seen[place] = true
					name := at("title")(one)
					if city := at("storefrontAddress.locality")(one); city != "" {
						name += " (" + city + ")"
					}
					places = append(places, Profile{ID: owner + "/" + place, Name: name})
				}

				return true, nil
			})
			if err != nil {
				return nil, err
			}
		}

		return places, nil
	},
	send: func(ctx context.Context, s *connector.Session, p *Post, _ string) (*Out, error) {
		body := map[string]any{"summary": p.Text, "topicType": "STANDARD"}
		if button := p.Options["button"]; button != "" {
			action := map[string]any{"actionType": button}
			if link := p.Options["link"]; link != "" {
				action["url"] = link
			}
			body["callToAction"] = action
		}
		if len(p.Files) > 0 {
			body["media"] = []any{map[string]any{"mediaFormat": "PHOTO", "sourceUrl": p.Files[0].Address}}
		}
		answer, err := s.Once(ctx, &connector.Call{URL: s.Base(businessPosts) + "/" + p.Profile.ID + "/localPosts", JSON: body, Sign: s.Bearer})
		if err != nil {
			return nil, err
		}
		decoded, err := connector.Decode(answer.Body)
		if err != nil {
			return nil, err
		}
		out := businessOut(decoded)
		if out.ID == "" {
			return nil, connector.Fail(connector.Unexpected, "name")
		}
		if at("state")(decoded) != "LIVE" {
			out.Later = true
		}

		return out, nil
	},
	look: func(ctx context.Context, s *connector.Session, p *Post, name string, sent, _ time.Time) (Answer, *Out, error) {
		if name != "" {
			post, err := s.Ask(ctx, &connector.Call{URL: s.Base(businessPosts) + "/" + name, Sign: s.Bearer})
			if err != nil {
				return Unknown, nil, err
			}
			switch at("state")(post) {
			case "LIVE":
				return IsOut, businessOut(post), nil
			case "REJECTED":
				return NotOut, nil, refusal("REJECTED")
			}

			return Unknown, nil, nil
		}
		list, err := s.Ask(ctx, &connector.Call{URL: s.Base(businessPosts) + "/" + p.Profile.ID + "/localPosts", Query: url.Values{"pageSize": {"100"}}, Sign: s.Bearer})
		if err != nil {
			return Unknown, nil, err
		}
		records, _ := connector.List(list, "localPosts")
		found, out := listed(records, sent, p.Text, at("summary"), "createTime", func(record any) *Out { return businessOut(record) })

		return found, out, nil
	},
}

func businessOut(post any) *Out {
	link := at("searchUrl")(post)
	if !strings.HasPrefix(link, "https://") {
		link = ""
	}

	return &Out{ID: at("name")(post), URL: link}
}
