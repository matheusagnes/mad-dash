package mails

import (
	"context"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/lang"
	"go.laravel.com/mail"

	"app/models"
)

// Account is about the account of its reader, in their language.
type Account struct {
	Subject string
	Text    []string
	Action  string
	URL     string
	Ending  string
	Brand   Brand
}

func (m Account) Build(context.Context) mail.Message {
	return m.Brand.on(mail.Message{Subject: m.Subject, View: "mails.account", Data: m})
}

func (m Account) queue(ctx context.Context, user *models.User) error {
	return mail.To(mail.Address{Name: user.Name, Email: user.Email}).Queue(ctx, m)
}

// Speaking gives the context where messages are in the language of the person.
func Speaking(ctx context.Context, user *models.User) context.Context {
	return lang.WithLocale(ctx, strings.ReplaceAll(user.Locale, "-", "_"))
}

// ChoosePassword sends the link that lets its reader choose a new password.
func ChoosePassword(ctx context.Context, from Brand, user *models.User, link string, lasts time.Duration) error {
	ctx = Speaking(ctx, user)

	return Account{
		Subject: lang.Get(ctx, "Choose a new password"),
		Text:    []string{lang.Get(ctx, "Somebody asked for a new password for your account. If it was you, use the button below.")},
		Action:  lang.Get(ctx, "Choose a new password"), URL: link,
		Ending: lang.Get(ctx, "The link works once, for :minutes minutes. If you did not ask for it, ignore this email: your password stays the same.", "minutes", int(lasts.Minutes())),
		Brand:  from,
	}.queue(ctx, user)
}

// PasswordChanged warns about a new password that might not be of who has the account.
func PasswordChanged(ctx context.Context, from Brand, user *models.User, studio string) error {
	ctx = Speaking(ctx, user)

	return Account{
		Subject: lang.Get(ctx, "Your password was changed"),
		Text:    []string{lang.Get(ctx, "Your account has a new password, and the other sessions were ended.")},
		Action:  lang.Get(ctx, "Open :name", "name", from.Title()), URL: studio,
		Ending: lang.Get(ctx, "If it was not you, choose a new password in the sign-in page and tell your administrator."),
		Brand:  from,
	}.queue(ctx, user)
}

// SecondFactor warns about a change in the second step of signing in.
func SecondFactor(ctx context.Context, from Brand, user *models.User, what models.Outcome, studio string) error {
	ctx = Speaking(ctx, user)
	subject := lang.Get(ctx, "Two-step sign-in was turned off")
	text := lang.Get(ctx, "Your account now opens with only the password.")
	switch what {
	case models.FactorOn:
		subject = lang.Get(ctx, "Two-step sign-in is on")
		text = lang.Get(ctx, "Signing in to your account now also asks for a code from your phone, and the other sessions were ended.")
	case models.FactorReset:
		text = lang.Get(ctx, "An administrator turned off the second step of your account, which now opens with only the password. Turn it on again in your account.")
	}

	return Account{
		Subject: subject, Text: []string{text},
		Action: lang.Get(ctx, "Open :name", "name", from.Title()), URL: studio + "/settings/account",
		Ending: lang.Get(ctx, "If you did not expect this, change your password and tell your administrator."),
		Brand:  from,
	}.queue(ctx, user)
}

// Passkey warns about a key that was added to an account, or taken away.
func Passkey(ctx context.Context, from Brand, user *models.User, added bool, name string, at time.Time, studio string) error {
	ctx = Speaking(ctx, user)
	subject := lang.Get(ctx, "A passkey was removed from your account")
	text := lang.Get(ctx, "It does not open your account any more:")
	if added {
		subject = lang.Get(ctx, "A passkey was added to your account")
		text = lang.Get(ctx, "It opens your account without the password:")
	}

	return Account{
		Subject: subject, Text: []string{text, name + " · " + at.UTC().Format("2006-01-02 15:04") + " UTC"},
		Action: lang.Get(ctx, "Open :name", "name", from.Title()), URL: studio + "/settings/account",
		Ending: lang.Get(ctx, "If it was not you, remove it, change your password and tell your administrator."),
		Brand:  from,
	}.queue(ctx, user)
}

// Provider warns that an account of Google, Microsoft or GitHub opens the one of the person, or
// that it does not any more.
func Provider(ctx context.Context, from Brand, user *models.User, opens bool, name string, at time.Time, studio string) error {
	ctx = Speaking(ctx, user)
	subject := lang.Get(ctx, "An account was unlinked from yours")
	text := lang.Get(ctx, "It does not open your account any more:")
	if opens {
		subject = lang.Get(ctx, "An account was linked to yours")
		text = lang.Get(ctx, "It opens your account here without the password:")
	}

	return Account{
		Subject: subject, Text: []string{text, name + " · " + at.UTC().Format("2006-01-02 15:04") + " UTC"},
		Action: lang.Get(ctx, "Open :name", "name", from.Title()), URL: studio + "/settings/account",
		Ending: lang.Get(ctx, "If it was not you, unlink it, change your password and tell your administrator."),
		Brand:  from,
	}.queue(ctx, user)
}

// NewSignIn tells about a sign-in somewhere new.
func NewSignIn(ctx context.Context, from Brand, user *models.User, device, ip string, at time.Time, studio string) error {
	ctx = Speaking(ctx, user)
	if device == "" {
		device = lang.Get(ctx, "Unknown device")
	}

	return Account{
		Subject: lang.Get(ctx, "New sign-in to your account"),
		Text: []string{
			lang.Get(ctx, "Somebody signed in to your account where you had not before:"),
			device + " · " + ip + " · " + at.UTC().Format("2006-01-02 15:04") + " UTC",
		},
		Action: lang.Get(ctx, "See my sessions"), URL: studio + "/settings/account",
		Ending: lang.Get(ctx, "If it was you, there is nothing to do. If not, end that session and change your password."),
		Brand:  from,
	}.queue(ctx, user)
}

// DirectoryHeld tells that the directory seems to have lost so many people that nothing was done.
func DirectoryHeld(ctx context.Context, from Brand, user *models.User, organization string, lost, all int, studio string) error {
	ctx = Speaking(ctx, user)

	return Account{
		Subject: lang.Get(ctx, "Many people are missing from the directory of :organization", "organization", organization),
		Text: []string{
			lang.Get(ctx, ":lost of the :all people that came from the directory are not in it any more, or are in none of the groups that give access. So many at once may be a mistake in the directory or in its settings, so nobody lost the access.", "lost", lost, "all", all),
			lang.Get(ctx, "Until this is solved, whoever leaves the company keeps the access here. If they all really left, ask who takes care of the server to run mad-dash:check-directory --all."),
		},
		Action: lang.Get(ctx, "See the members"), URL: studio + "/settings/members",
		Ending: lang.Get(ctx, "You receive this because you are an administrator."),
		Brand:  from,
	}.queue(ctx, user)
}

// ConnectionNeedsYou tells that an account of another service has to be connected again. The
// brand is the one of the organization, whose name is in the text.
func ConnectionNeedsYou(ctx context.Context, from Brand, user *models.User, organization string, connection *models.ConnectorConnection, studio string) error {
	ctx = Speaking(ctx, user)
	subject := lang.Get(ctx, "Connect again: :name", "name", connection.Name)
	text := lang.Get(ctx, "This connection of :organization does not work any more, so its numbers stopped being updated. What was already read is still there.", "organization", organization)
	if connection.Status == models.ConnectionExpiring {
		subject = lang.Get(ctx, "This connection ends soon: :name", "name", connection.Name)
		text = lang.Get(ctx, "This connection of :organization ends in a few days, and only a person can renew it. Connect it again before that, and nothing stops.", "organization", organization)
	}

	return Account{
		Subject: subject, Text: []string{text},
		Action: lang.Get(ctx, "Open the connections"), URL: studio + "/connectors",
		Ending: lang.Get(ctx, "You receive this because you made this connection, or because you are an administrator."),
		Brand:  from,
	}.queue(ctx, user)
}

// ReadingStopped is about an account that the schedule could not read. The columns of a file are what only
// a person can decide about.
func ReadingStopped(ctx context.Context, from Brand, user *models.User, organization, account string, columns bool, studio string) error {
	ctx = Speaking(ctx, user)
	text := []string{lang.Get(ctx, "The last reading of this account of :organization failed, so its numbers stopped being updated. What was already read is still there.", "organization", organization)}
	if columns {
		text = append(text, lang.Get(ctx, "A column is gone, or its values are of another type. Nothing is changed before somebody looks at the columns and confirms them."))
	}

	return Account{
		Subject: lang.Get(ctx, "Not updated: :name", "name", account), Text: text,
		Action: lang.Get(ctx, "Open the connections"), URL: studio + "/connectors",
		Ending: lang.Get(ctx, "You receive this because you connected this account, or because you are an administrator."),
		Brand:  from,
	}.queue(ctx, user)
}

// PostAccountNeedsYou tells that an account where the organization publishes has to be connected again.
func PostAccountNeedsYou(ctx context.Context, from Brand, user *models.User, organization, account string, isEnding bool, studio string) error {
	ctx = Speaking(ctx, user)
	subject := lang.Get(ctx, "Connect again: :name", "name", account)
	text := lang.Get(ctx, "This account of :organization does not work any more, so nothing is published through it until somebody connects it again.", "organization", organization)
	if isEnding {
		subject = lang.Get(ctx, "This connection ends soon: :name", "name", account)
		text = lang.Get(ctx, "This account of :organization ends in a few days, and only a person can renew it. Connect it again before that, and the scheduled posts go out.", "organization", organization)
	}

	return Account{
		Subject: subject, Text: []string{text},
		Action: lang.Get(ctx, "Open the connections"), URL: studio + "/posts/accounts",
		Ending: lang.Get(ctx, "You receive this because you made this connection, or because you are an administrator."),
		Brand:  from,
	}.queue(ctx, user)
}

// PostNeedsYou tells that a post did not go out, or that nobody knows whether it did.
func PostNeedsYou(ctx context.Context, from Brand, user *models.User, post, profile string, inDoubt bool, address string) error {
	ctx = Speaking(ctx, user)
	subject := lang.Get(ctx, "This post was not published: :name", "name", post)
	text := lang.Get(ctx, "The post for :profile did not go out. Open it to see why, and confirm it again if you still want it.", "profile", profile)
	if inDoubt {
		subject = lang.Get(ctx, "Check this post: :name", "name", post)
		text = lang.Get(ctx, "The network did not answer when the post was sent to :profile, so it may be there or not. Nothing was sent again. Look at the profile and say in the post whether it is there.", "profile", profile)
	}

	return Account{
		Subject: subject, Text: []string{text},
		Action: lang.Get(ctx, "Open the post"), URL: address,
		Ending: lang.Get(ctx, "You receive this because you wrote or confirmed this post."),
		Brand:  from,
	}.queue(ctx, user)
}

// TablesNotMade tells which generated tables a schedule could not make.
func TablesNotMade(ctx context.Context, from Brand, user *models.User, organization string, tables []string, studio string) error {
	ctx = Speaking(ctx, user)
	subject := lang.Get(ctx, "A generated table was not made: :name", "name", tables[0])
	if len(tables) > 1 {
		subject = lang.Get(ctx, ":count generated tables were not made", "count", len(tables))
	}

	return Account{
		Subject: subject,
		Text: []string{
			lang.Get(ctx, "These tables of :organization were not made at their time. Their dashboards still show the rows from before.", "organization", organization),
			strings.Join(tables, ", "),
			lang.Get(ctx, "You will only get another email about them if they work again and then fail."),
		},
		Action: lang.Get(ctx, "See what happened"), URL: studio + "/transforms",
		Ending: lang.Get(ctx, "You receive this because you made one of these tables, or because you are an administrator."),
		Brand:  from,
	}.queue(ctx, user)
}

// CopyStopped tells that a table is not copied to the lake any more, because of these columns or, without
// any, because it is gone.
func CopyStopped(ctx context.Context, from Brand, user *models.User, organization, table string, columns []string, page string) error {
	ctx = Speaking(ctx, user)
	why := lang.Get(ctx, "This table of :organization is not in its database any more.", "organization", organization)
	if len(columns) > 0 {
		why = lang.Get(ctx, "These columns are gone from the database of :organization, or have another type: :columns.", "organization", organization, "columns", strings.Join(columns, ", "))
	}

	return Account{
		Subject: lang.Get(ctx, "The copy of :table stopped", "table", table),
		Text: []string{
			why,
			lang.Get(ctx, "Its dashboards still show the rows of the last copy, and no new ones arrive until somebody decides what to do."),
			lang.Get(ctx, "You will only get another email about this table if something else changes."),
		},
		Action: lang.Get(ctx, "Decide what to do"), URL: page,
		Ending: lang.Get(ctx, "You receive this because you chose to copy this table, or because you are an administrator."),
		Brand:  from,
	}.queue(ctx, user)
}

// TestsFailed tells which tests of a model began to fail.
func TestsFailed(ctx context.Context, from Brand, user *models.User, dataset string, tests []string, page string) error {
	ctx = Speaking(ctx, user)
	subject := lang.Get(ctx, "A test of :model failed: :name", "model", dataset, "name", tests[0])
	if len(tests) > 1 {
		subject = lang.Get(ctx, ":count tests of :model failed", "count", len(tests), "model", dataset)
	}

	return Account{
		Subject: subject,
		Text: []string{
			lang.Get(ctx, "A number of the model :model is not the one that was expected, or could not be read. Look before you trust the dashboards that use it.", "model", dataset),
			strings.Join(tests, ", "),
			lang.Get(ctx, "You will only get another email about them if they pass again and then fail."),
		},
		Action: lang.Get(ctx, "See what happened"), URL: page,
		Ending: lang.Get(ctx, "You receive this because you made one of these tests, or because you are an administrator."),
		Brand:  from,
	}.queue(ctx, user)
}

// AdsNeedYou tells that a change of the ads was not made, or that nobody knows whether it was.
func AdsNeedYou(ctx context.Context, from Brand, user *models.User, name, account string, inDoubt bool, address string) error {
	ctx = Speaking(ctx, user)
	subject := lang.Get(ctx, "The ads were not changed: :name", "name", name)
	text := lang.Get(ctx, "What you confirmed in :account was not done. Open it to see why, and confirm it again if you still want it.", "account", account)
	if inDoubt {
		subject = lang.Get(ctx, "Check these ads: :name", "name", name)
		text = lang.Get(ctx, "The network did not answer when the change was sent to :account, so it may be done or not. Nothing was sent again. Look at the account and say in the studio how it is.", "account", account)
	}

	return Account{
		Subject: subject, Text: []string{text},
		Action: lang.Get(ctx, "Open the change"), URL: address,
		Ending: lang.Get(ctx, "You receive this because you confirmed this change, or administer the account."),
		Brand:  from,
	}.queue(ctx, user)
}

// PostHeld tells who confirmed a post that it waits for them again.
func PostHeld(ctx context.Context, from Brand, user *models.User, post, address string) error {
	ctx = Speaking(ctx, user)

	return Account{
		Subject: lang.Get(ctx, "A change was asked for in this post: :name", "name", post),
		Text:    []string{lang.Get(ctx, "Somebody asked for a change after the post was confirmed, so it does not go out at its time. Read what was asked. Then change the post, or confirm it again as it is.")},
		Action:  lang.Get(ctx, "Open the post"), URL: address,
		Ending: lang.Get(ctx, "You receive this because you wrote or confirmed this post."),
		Brand:  from,
	}.queue(ctx, user)
}

// PostAnswers is what customers said of posts through a link, in one email.
type PostAnswers struct {
	Link                        string
	URL                         string
	Approved, Changes, Comments int
}

func (a PostAnswers) Send(ctx context.Context, from Brand, user *models.User) error {
	ctx = Speaking(ctx, user)
	var text []string
	if a.Approved > 0 {
		text = append(text, lang.Get(ctx, "Approved: :count", "count", strconv.Itoa(a.Approved)))
	}
	if a.Changes > 0 {
		text = append(text, lang.Get(ctx, "Asked for a change: :count", "count", strconv.Itoa(a.Changes)))
	}
	if a.Comments > 0 {
		text = append(text, lang.Get(ctx, "Commented: :count", "count", strconv.Itoa(a.Comments)))
	}

	return Account{
		Subject: lang.Get(ctx, "Answers about your posts: :name", "name", a.Link), Text: text,
		Action: lang.Get(ctx, "Open the posts"), URL: a.URL,
		Ending: lang.Get(ctx, "You receive this because you made this link. An approval does not publish anything."),
		Brand:  from,
	}.queue(ctx, user)
}

// PostLinkStopped tells once that a link to posts opens nothing now.
func PostLinkStopped(ctx context.Context, from Brand, user *models.User, name, address string) error {
	ctx = Speaking(ctx, user)

	return Account{
		Subject: lang.Get(ctx, "This link to posts is closed: :name", "name", name),
		Text:    []string{lang.Get(ctx, "One of its posts is of another customer now, or its customer was archived, so nobody outside sees it. Choose its posts again to open it.")},
		Action:  lang.Get(ctx, "Open the posts"), URL: address,
		Ending: lang.Get(ctx, "You receive this because you made this link. It is sent once."),
		Brand:  from,
	}.queue(ctx, user)
}
