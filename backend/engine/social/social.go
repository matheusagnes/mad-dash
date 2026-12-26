// Package social publishes posts at the networks. Nothing else here writes at a service, and nothing
// here decides that something goes out: whoever calls Send already has the confirmation of a person.
//
// Publishing twice is the worst that can happen. So what a network does is in parts: Prepare sends
// the files and publishes nothing, so it can be done again, and Send is asked for once. When its
// answer is lost, Look asks the network whether the post is there.
package social

import (
	"context"
	"io"
	"slices"
	"time"

	"app/engine/connector"
)

// Kind is where in the network a post goes.
type Kind string

const (
	Feed  Kind = "feed"
	Reel  Kind = "reel"
	Story Kind = "story"
	// Photos is for a network with other rules for them.
	Photos Kind = "photos"
)

// mostFiles is our own limit, for the networks that do not say theirs.
const mostFiles = 20

// Network is one of the places to publish.
type Network struct {
	Name  string // stored with each profile, so it cannot change
	Title string
	Docs  string // the official page that this was written from
	Login *connector.OAuth
	Limit []connector.Limit
	// Rules has one for each kind of post.
	Rules []Rules
	// PerDay is how many posts the network takes from a profile in a day, or zero when it does not say.
	PerDay int
	Fields []Field
	// Approval is for a network that only publishes for everyone when the app was approved by it.
	Approval bool

	who      func(ctx context.Context, s *connector.Session) (*connector.Identity, error)
	profiles func(ctx context.Context, s *connector.Session) ([]Profile, error)
	// also checks what the rules cannot say.
	also func(p *Post) []Problem
	// choices are the ones of the profile now, by the name of the field.
	choices func(ctx context.Context, s *connector.Session, p *Profile) (map[string][]Choice, error)
	// prepare may be nil, for a network that takes everything at once.
	prepare func(ctx context.Context, s *connector.Session, p *Post) (reference string, err error)
	ready   func(ctx context.Context, s *connector.Session, p *Post, reference string) (bool, error)
	send    func(ctx context.Context, s *connector.Session, p *Post, reference string) (*Out, error)
	look    func(ctx context.Context, s *connector.Session, p *Post, reference string, sent, now time.Time) (Answer, *Out, error)
}

// Profile is a page, a channel or an account where posts go.
type Profile struct {
	ID      string            `json:"id"`
	Name    string            `json:"name"`
	Details map[string]string `json:"details"`
}

// Field is something that only this network asks about a post.
type Field struct {
	Name     string   `json:"name"`
	Kind     string   `json:"kind"` // text, choice, yes
	Required bool     `json:"required"`
	Choices  []string `json:"choices"`
	Max      int      `json:"max"`
	// Live choices come from the profile.
	Live bool `json:"live"`
}

const (
	TextField   = "text"
	ChoiceField = "choice"
	YesField    = "yes"
	LinkField   = "link"
)

type Choice struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// Post is exactly what a person confirmed.
type Post struct {
	Profile Profile
	Kind    Kind
	Text    string
	Options map[string]string
	Files   []File
}

const (
	Image = "image"
	Video = "video"
)

type File struct {
	Kind          string // Image or Video
	Type          string // as image/jpeg
	Bytes         int64
	Width, Height int
	Seconds       float64
	Alt           string
	Digest        string // of the content
	// Address is where the network may fetch it for a while.
	Address string
	Open    func() (io.ReadSeekCloser, error)
}

// Out is a post that is at the network.
type Out struct {
	ID  string
	URL string
	// Later is for a network that has the post and did not finish with it: Look says how it ended.
	Later bool
}

// Answer is what a network says of a post whose answer was lost.
type Answer int

const (
	Unknown Answer = iota // nobody can tell, or not yet
	IsOut
	NotOut
)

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

func (n *Network) Profiles(ctx context.Context, s *connector.Session) ([]Profile, error) {
	return n.profiles(ctx, s)
}

func (n *Network) Choices(ctx context.Context, s *connector.Session, p *Profile) (map[string][]Choice, error) {
	if n.choices == nil {
		return map[string][]Choice{}, nil
	}

	return n.choices(ctx, s, p)
}

// Prepare sends what comes before the post. Nothing is published by it, however often it runs.
func (n *Network) Prepare(ctx context.Context, s *connector.Session, p *Post) (reference string, err error) {
	if n.prepare == nil {
		return "", nil
	}

	return n.prepare(ctx, s, p)
}

// Ready tells whether the network finished with the files.
func (n *Network) Ready(ctx context.Context, s *connector.Session, p *Post, reference string) (bool, error) {
	if n.ready == nil {
		return true, nil
	}

	return n.ready(ctx, s, p, reference)
}

// Send publishes, and is never called twice for the same confirmation.
func (n *Network) Send(ctx context.Context, s *connector.Session, p *Post, reference string) (*Out, error) {
	return n.send(ctx, s, p, reference)
}

// Look asks whether a post that was sent at a moment is there.
func (n *Network) Look(ctx context.Context, s *connector.Session, p *Post, reference string, sent, now time.Time) (Answer, *Out, error) {
	return n.look(ctx, s, p, reference, sent, now)
}

// Refused tells whether an error of Send says that nothing was published. For any other the answer
// was lost, and the post may be there.
func Refused(err error) bool {
	failure := connector.FailureOf(err)
	if failure == nil {
		return false
	}
	switch failure.Code {
	case connector.Unauthorized, connector.Forbidden, connector.Limited, connector.Rejected, connector.Missing:
		return failure.Status < 500
	case connector.Refused:
		return failure.Reason != "redirect" // the others never left
	}

	return false
}

// settles is how long a network may take to show what it just published.
const settles = 5 * time.Minute

// listed looks for a post in the last ones of a profile. Not being there proves nothing: a list may
// be late, or not have this kind of post.
func listed(records []any, sent time.Time, text string, said func(record any) string, timeAt string, out func(record any) *Out) (Answer, *Out) {
	if same(text) == "" {
		return Unknown, nil // any other post without words would do
	}
	for _, record := range records {
		at, ok := connector.ParseMoment(connector.Plain(connector.At(record, timeAt)), time.UTC)
		if millis, isNumber := connector.At(record, timeAt).(int64); isNumber {
			at, ok = time.UnixMilli(millis), true
		}
		if ok && !at.Before(sent.Add(-time.Minute)) && same(said(record)) == same(text) {
			return IsOut, out(record)
		}
	}

	return Unknown, nil
}

func at(path string) func(record any) string {
	return func(record any) string { return connector.Plain(connector.At(record, path)) }
}
