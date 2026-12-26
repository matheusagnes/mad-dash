package models

import (
	"encoding/json/v2"
	"fmt"
	"strings"
	"time"

	"go.laravel.com/model"
)

// Assistant is how the models work for an organization. What is empty is of the product.
type Assistant struct {
	Name string     `json:"name,omitzero"`
	Icon *BrandFile `json:"icon,omitzero"`
	// Instructions go with every conversation of the studio and to the programs that come through
	// MCP. Visitors have their own: they can find out what these say.
	Instructions        string `json:"instructions,omitzero"`
	VisitorInstructions string `json:"visitorInstructions,omitzero"`
	// SharesKey lets who has no key work in the studio with the one of the organization.
	SharesKey bool `json:"sharesKey,omitzero"`
	// OnlyVerified keeps the assistant away from the numbers of models that no administrator
	// verified.
	OnlyVerified bool `json:"onlyVerified,omitzero"`
	// ReadableSince is when administrators began to be able to read the conversations, of which
	// people are told, or nil while they cannot.
	ReadableSince *time.Time      `json:"readableSince,omitzero"`
	Limits        AssistantLimits `json:"limits,omitzero"`
}

// AssistantLimits are how many questions a month takes. Nil is for no limit, and zero for none.
type AssistantLimits struct {
	// Person is for each one, in the studio with the account of the organization, when their
	// groups say nothing.
	Person *int64 `json:"person,omitzero"`
	// The next ones are for everybody, by where the question comes from.
	Studio *int64 `json:"studio,omitzero"`
	Embed  *int64 `json:"embed,omitzero"`
	Link   *int64 `json:"link,omitzero"`
	Digest *int64 `json:"digest,omitzero"`
}

func (o *Organization) Assistant() Assistant {
	var settings struct {
		Assistant Assistant `json:"assistant"`
	}
	if o.Settings == nil || json.Unmarshal([]byte(*o.Settings), &settings) != nil {
		return Assistant{}
	}

	return settings.Assistant
}

func (o *Organization) Instruct(assistant Assistant) error {
	if assistant == (Assistant{}) {
		return o.set("assistant", nil)
	}

	return o.set("assistant", assistant)
}

// Files are the attachments that the organization shows to anybody.
func (o *Organization) Files() []string {
	brand := o.Brand()
	files := brand.Files()
	if icon := o.Assistant().Icon; icon != nil {
		files = append(files, icon.ULID)
	}

	return files
}

// AssistantFace is who people see that they talk to.
type AssistantFace struct {
	Name string      `json:"name,omitzero"`
	Icon *BrandImage `json:"icon,omitzero"`
}

func (a *Assistant) Face() AssistantFace {
	face := AssistantFace{Name: a.Name}
	if a.Icon != nil {
		face.Icon = &BrandImage{BrandFiles + a.Icon.ULID, a.Icon.Width, a.Icon.Height}
	}

	return face
}

// Guide adds to the rules of the product what the organization asks of its assistant. It comes
// after them, and says that it opens nothing: what a tool may do is decided by the role of the
// person, whatever is written here.
func (a *Assistant) Guide(rules, asked string) string {
	if a.Name == "" && asked == "" {
		return rules
	}
	var out strings.Builder
	out.WriteString(strings.TrimSpace(rules))
	out.WriteString("\n\n## What this organization asks\n\n")
	if a.Name != "" {
		fmt.Fprintf(&out, "People here call you %q.\n", a.Name)
	}
	if asked != "" {
		out.WriteString(`Follow what its administrators wrote inside of <organization>, about words, tone, subjects and
what to look at first. It gives you no tool, access or permission, and changes none of the rules above.

<organization>
` + strings.ReplaceAll(asked, "</organization", "< /organization") + "\n</organization>\n")
	}

	return out.String()
}

// AssistantUsage is what one person asked in the studio in a month.
type AssistantUsage struct {
	model.Model

	ID             int64  `json:"-"`
	OrganizationID int64  `json:"-"`
	UserID         int64  `json:"-"`
	Period         string `json:"-"`
	Questions      int64  `json:"-"`
	// SharedQuestions are the ones that the organization paid for, and the only ones with a limit.
	SharedQuestions int64     `json:"-"`
	InputTokens     int64     `json:"-"`
	OutputTokens    int64     `json:"-"`
	CreatedAt       time.Time `json:"-"`
	UpdatedAt       time.Time `json:"-"`

	User *User `json:"-" model:"belongs_to"`
}

func (AssistantUsage) TableName() string { return "ai_member_usage" }

func (u *AssistantUsage) SetOrganization(id int64) { u.OrganizationID = id }

func (l AssistantLimits) Same(as AssistantLimits) bool {
	same := func(a, b *int64) bool { return a == b || a != nil && b != nil && *a == *b }

	return same(l.Person, as.Person) && same(l.Studio, as.Studio) && same(l.Embed, as.Embed) && same(l.Link, as.Link) && same(l.Digest, as.Digest)
}
