package assistant

import (
	"net/http"
	"regexp"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/aikeys"
	"app/api"
	"app/audit"
	"app/conversations"
	"app/input"
	"app/models"
	"app/tenant"
)

type person struct {
	ULID  string `json:"ulid"`
	Name  string `json:"name"`
	Email string `json:"email"`
}

func personOf(u *models.User) person { return person{u.ULID, u.Name, u.Email} }

var month = regexp.MustCompile(`\A[0-9]{4}-(0[1-9]|1[0-2])\z`)

// Usage is what the organization spent in a month, by where it came from and by person.
func Usage(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r, input.F("period", "sometimes|nullable|string", input.Matching(month.MatchString)))
	if err != nil {
		return web.Fail(err)
	}
	period := data.String("period")
	if period == "" {
		period = aikeys.Month(r)
	}
	spent, err := aikeys.Used(r, period)
	if err != nil {
		return web.Fail(err)
	}
	rows, err := tenant.Query[models.AssistantUsage](r).WhereEq("period", period).With("user").OrderByDesc("questions").OrderBy("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	rated, err := conversations.Ratings(r, period)
	if err != nil {
		return web.Fail(err)
	}

	type origin struct {
		Name aikeys.Surface `json:"origin"`
		aikeys.Spent
	}
	type member struct {
		person
		aikeys.Spent
		conversations.Rated
	}
	origins, members := make([]origin, len(aikeys.Surfaces)), make([]member, len(rows))
	for i, surface := range aikeys.Surfaces {
		origins[i] = origin{surface, spent[surface]}
	}
	for i := range rows {
		row := &rows[i]
		members[i] = member{personOf(row.User), aikeys.Spent{Questions: row.Questions, Input: row.InputTokens, Output: row.OutputTokens}, rated[row.UserID]}
	}

	return api.OK(struct {
		Period  string   `json:"period"`
		Origins []origin `json:"origins"`
		People  []member `json:"people"`
	}{period, origins, members})
}

// readable are the conversations that administrators may read, or an error while people were
// not told that they can.
func readable(r *web.Request) (*model.Builder[models.Conversation], error) {
	since := tenant.Organization(r).Assistant().ReadableSince
	if since == nil {
		return nil, api.Fail(http.StatusForbidden, api.AuthForbidden, "Conversations are only of who had them, until an administrator opens them for reading.")
	}

	return tenant.Query[models.Conversation](r).With("user").Where("updated_at", ">=", *since), nil
}

type reviewed struct {
	summary
	Person person `json:"person"`
}

// reviewedOf leaves out the title of what began before people were told: it is what they wrote.
func reviewedOf(r *web.Request, c *models.Conversation) reviewed {
	shown := reviewed{summaryOf(c), personOf(c.User)}
	if c.CreatedAt.Before(*tenant.Organization(r).Assistant().ReadableSince) {
		shown.Title = ""
	}

	return shown
}

func IndexReviews(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r,
		input.F("person", "sometimes|nullable|string|max:26"),
		input.F("rating", "sometimes|nullable|string", input.In(string(models.Good), string(models.Bad))),
	)
	if err != nil {
		return web.Fail(err)
	}
	query, err := readable(r)
	if err != nil {
		return web.Fail(err)
	}
	if ulid := data.String("person"); ulid != "" {
		query = query.WhereIn("user_id", db.Table("users").WhereEq("ulid", ulid).Select("id"))
	}
	if rating := data.String("rating"); rating != "" {
		query = query.WhereIn("id", db.Table("agent_conversation_messages").WhereEq("rating", rating).
			Where("created_at", ">=", *tenant.Organization(r).Assistant().ReadableSince).Select("conversation_id"))
	}
	page, err := query.OrderByDesc("updated_at").OrderByDesc("id").Paginate(r, r.Page(25))
	if err != nil {
		return web.Fail(err)
	}
	found := page.Items()
	all := make([]reviewed, len(found))
	for i := range found {
		all[i] = reviewedOf(r, &found[i])
	}

	return api.Page(page, all)
}

// ShowReview has what was said and the names of the tools, and not what they gave: those are
// rows, read with the access of somebody else. Each reading is in the audit trail.
func ShowReview(r *web.Request) *web.Response {
	query, err := readable(r)
	if err != nil {
		return web.Fail(err)
	}
	id := r.PathValue("conversation")
	conversation, err := query.WhereEq("id", id).First(r)
	if db.IsNotFound(err) {
		return web.Fail(conversations.NotFound(id))
	}
	if err != nil {
		return web.Fail(err)
	}
	rows, err := conversations.Since(r, &conversation, *tenant.Organization(r).Assistant().ReadableSince)
	if err != nil {
		return web.Fail(err)
	}
	type message struct {
		ID        string         `json:"id"`
		Role      string         `json:"role"`
		Content   string         `json:"content"`
		Tools     []string       `json:"tools"`
		Rating    *models.Rating `json:"rating"`
		Remark    *string        `json:"remark"`
		CreatedAt *string        `json:"createdAt"`
	}
	messages := make([]message, len(rows))
	for i := range rows {
		row := &rows[i]
		calls, err := conversations.Calls(row)
		if err != nil {
			return web.Fail(err)
		}
		used := make([]string, len(calls))
		for j, call := range calls {
			used[j] = call.Name
		}
		messages[i] = message{row.ID, row.Role, row.Content, used, row.Rating, row.Remark, api.Time(&row.CreatedAt)}
	}
	if err := audit.Record(r, models.ConversationRead, audit.OfUser(conversation.User), audit.Details{"conversation": conversation.ID}); err != nil {
		return web.Fail(err)
	}

	return api.OK(struct {
		reviewed
		Messages []message `json:"messages"`
	}{reviewedOf(r, &conversation), messages})
}

// Rate is what the person thinks of an answer. Null takes it back.
func Rate(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r,
		input.F("rating", "present|nullable|string", input.In(string(models.Good), string(models.Bad))),
		input.F("remark", "sometimes|nullable|string|max:1000"),
	)
	if err != nil {
		return web.Fail(err)
	}
	conversation, err := conversations.Find(r, r.PathValue("conversation"))
	if err != nil {
		return web.Fail(err)
	}
	if err := conversations.Rate(r, conversation, r.PathValue("message"), models.Rating(data.String("rating")), data.String("remark")); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}
