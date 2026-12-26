// Package advertising changes the ads of an account at its network: it stops one, starts it again or
// puts another creative in it. Nothing here decides that something is changed: whoever calls Send
// already has the confirmation of a person, and checked how much it may spend.
//
// Each change says how things have to be, and not what to do to them, so one that arrives twice does
// the same as one. Even so it is sent once: when its answer is lost, Read tells how things are.
package advertising

import (
	"context"
	"slices"
	"time"

	"app/engine/connector"
)

// Money is in hundredths of the currency of the account, whatever parts the currency has.
type Money int64

// Kind is what a change does.
type Kind string

const (
	Pause   Kind = "pause"
	Resume  Kind = "resume"
	Replace Kind = "creative" // the creative of an ad
	Promote Kind = "boost"    // a post that is out, in a campaign of its own
)

// Kinds are the changes of what the account already has.
var Kinds = []Kind{Pause, Resume, Replace}

// Level is what is changed.
type Level string

const (
	Campaign Level = "campaign"
	Ad       Level = "ad"
)

var Levels = []Level{Campaign, Ad}

// Account is an ad account that a login opens.
type Account struct {
	ID       string
	Name     string
	Currency string
	Timezone string
}

// Thing is a campaign or an ad, as the network says that it is now.
type Thing struct {
	Level Level  `json:"level"`
	ID    string `json:"id"`
	Name  string `json:"name"`
	// Account is whose it is. A login may open many.
	Account      string `json:"account"`
	CampaignID   string `json:"campaignId"`
	CampaignName string `json:"campaignName"`
	// On is its own switch, and State what the network says of it, which also depends on the campaign,
	// on the review and on the payment.
	On    bool   `json:"on"`
	State string `json:"state"`
	// Daily is what it may spend in a day, and Left what remains of a budget for all of its time. Both
	// are zero when the network does not say.
	Daily        Money  `json:"daily"`
	Left         Money  `json:"left"`
	CreativeID   string `json:"creativeId"`
	CreativeName string `json:"creativeName"`
}

// MostIn is the most that it may spend in some days, today included.
func (t *Thing) MostIn(days int) Money { return t.Daily*Money(days) + t.Left }

// MostDays is how long a post may be promoted from here.
const MostDays = 30

// Boost is a post that is out and what to spend on it. Amount is for all of its days: nothing here says
// how much goes in each one.
type Boost struct {
	Place     string   `json:"place"`   // the network where the post is
	Profile   string   `json:"profile"` // the page, by its id there
	Post      string   `json:"post"`
	Name      string   `json:"name"` // of the page
	Text      string   `json:"text"`
	URL       string   `json:"url"`
	Amount    Money    `json:"amount"`
	Days      int      `json:"days"`
	Countries []string `json:"countries"`
	AgeMin    int      `json:"ageMin"`
	AgeMax    int      `json:"ageMax"`
}

// Creative is what an ad shows.
type Creative struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Text string `json:"text"`
}

// Change is exactly what a person confirmed.
type Change struct {
	Kind     Kind
	Level    Level
	ID       string
	Creative string // of Replace
}

// Fits tells whether a change is of a kind of thing.
func Fits(kind Kind, level Level) bool {
	return slices.Contains(Kinds, kind) && slices.Contains(Levels, level) && (kind != Replace || level == Ad)
}

// IsDone tells whether the thing is already as the change wants it.
func (c *Change) IsDone(now *Thing) bool {
	switch c.Kind {
	case Pause:
		return !now.On
	case Resume:
		return now.On
	case Replace:
		return now.CreativeID == c.Creative
	}

	return false
}

// Network is one of the places with ads.
type Network struct {
	// Name is the one of the connector that reads the same accounts, so that what is read leads to what
	// is changed.
	Name  string
	Title string
	Docs  string
	Login *connector.OAuth
	Limit []connector.Limit
	// Approval is for a network that has to look at the app before it changes accounts of other people.
	Approval bool

	who       func(ctx context.Context, s *connector.Session) (*connector.Identity, error)
	accounts  func(ctx context.Context, s *connector.Session) ([]Account, error)
	spent     func(ctx context.Context, s *connector.Session, account string) (Money, error)
	campaigns func(ctx context.Context, s *connector.Session, account *Account) ([]Thing, error)
	ads       func(ctx context.Context, s *connector.Session, account *Account, campaign string) ([]Thing, error)
	creatives func(ctx context.Context, s *connector.Session, account string) ([]Creative, error)
	read      func(ctx context.Context, s *connector.Session, account *Account, level Level, id string) (*Thing, error)
	send      func(ctx context.Context, s *connector.Session, change *Change) error

	// Places are the networks whose posts it can promote.
	Places []string
	boost  func(ctx context.Context, s *connector.Session, account *Account, boost *Boost, name string, until time.Time) (string, error)
	retire func(ctx context.Context, s *connector.Session, campaign string) error
}

// All are the networks whose ads can be changed.
var All = []*Network{meta}

// Find gives nil when there is none with the name.
func Find(name string) *Network {
	i := slices.IndexFunc(All, func(n *Network) bool { return n.Name == name })
	if i < 0 {
		return nil
	}

	return All[i]
}

func (n *Network) Who(ctx context.Context, s *connector.Session) (*connector.Identity, error) {
	return n.who(ctx, s)
}

func (n *Network) Accounts(ctx context.Context, s *connector.Session) ([]Account, error) {
	return n.accounts(ctx, s)
}

// Spent is what the account spent in this month, by its own calendar.
func (n *Network) Spent(ctx context.Context, s *connector.Session, account string) (Money, error) {
	return n.spent(ctx, s, account)
}

// Campaigns are the ones that can still be changed.
func (n *Network) Campaigns(ctx context.Context, s *connector.Session, account *Account) ([]Thing, error) {
	return n.campaigns(ctx, s, account)
}

func (n *Network) Ads(ctx context.Context, s *connector.Session, account *Account, campaign string) ([]Thing, error) {
	return n.ads(ctx, s, account, campaign)
}

// Creatives are the newest ones of the account.
func (n *Network) Creatives(ctx context.Context, s *connector.Session, account string) ([]Creative, error) {
	return n.creatives(ctx, s, account)
}

// Read gives a campaign or an ad of the account. One of another account is not there.
func (n *Network) Read(ctx context.Context, s *connector.Session, account *Account, level Level, id string) (*Thing, error) {
	found, err := n.read(ctx, s, account, level, id)
	if err != nil {
		return nil, err
	}
	if found.ID != id || found.Account != account.ID {
		return nil, connector.Fail(connector.Missing, "account")
	}

	return found, nil
}

// Boost makes a paused campaign for a post, and gives its id. It spends nothing: only turning it on
// does. An answer that is lost may leave a paused one behind.
func (n *Network) Boost(ctx context.Context, s *connector.Session, account *Account, boost *Boost, name string, until time.Time) (string, error) {
	if !slices.Contains(n.Places, boost.Place) {
		return "", connector.Fail(connector.Refused, "place")
	}

	return n.boost(ctx, s, account, boost, name, until)
}

// Retire puts a campaign away for good. It cannot be turned on any more.
func (n *Network) Retire(ctx context.Context, s *connector.Session, campaign string) error {
	return n.retire(ctx, s, campaign)
}

// Send changes it, and is never called twice for the same confirmation.
func (n *Network) Send(ctx context.Context, s *connector.Session, change *Change) error {
	return n.send(ctx, s, change)
}
