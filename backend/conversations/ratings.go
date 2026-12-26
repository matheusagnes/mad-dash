package conversations

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/engine/llm"
	"app/models"
	"app/tenant"
)

// ReadableSince are the conversations with something that administrators may read, from a moment
// on: what was written by somebody who had been told. The rating is of an answer there, or empty.
func ReadableSince(ctx context.Context, moment time.Time, rating models.Rating) *model.Builder[models.Conversation] {
	written := db.Table("agent_conversation_messages").WhereColumn("agent_conversation_messages.conversation_id", "=", "agent_conversations.id").
		WhereEq("agent_conversation_messages.told", true).Where("agent_conversation_messages.created_at", ">=", moment)
	if rating != "" {
		written = written.WhereEq("agent_conversation_messages.rating", string(rating))
	}

	return tenant.Query[models.Conversation](ctx).WhereExists(written)
}

// Since are the messages that administrators may read, the newest ones when there are too many.
func Since(ctx context.Context, conversation *models.Conversation, moment time.Time) ([]models.ConversationMessage, error) {
	found, err := messages(conversation).WhereEq("told", true).Where("created_at", ">=", moment).OrderByDesc("id").Limit(maxMessages).Get(ctx)
	slices.Reverse(found)

	return found, err
}

// Rate stores what the person thinks of an answer, or forgets it with an empty rating.
func Rate(ctx context.Context, conversation *models.Conversation, message string, rating models.Rating, remark string) error {
	values := db.Values{"rating": nil, "remark": nil}
	if rating != "" {
		values["rating"] = string(rating)
		if remark = strings.TrimSpace(remark); remark != "" {
			values["remark"] = remark
		}
	}
	answer, err := messages(conversation).WhereEq("id", message).WhereEq("role", string(llm.Assistant)).First(ctx)
	if db.IsNotFound(err) {
		return api.Fail(http.StatusNotFound, api.ResourceNotFound, "There is no such answer.")
	}
	if err != nil {
		return err
	}

	return model.Update(ctx, &answer, values)
}

// Rated is how many answers somebody found good and bad.
type Rated struct {
	Good int64 `json:"good"`
	Bad  int64 `json:"bad"`
}

// Ratings are of the answers of a month, by the ID of who gave them. They say nothing of what
// was asked.
func Ratings(ctx context.Context, month string) (map[int64]Rated, error) {
	begins, err := time.Parse("2006-01", month)
	if err != nil {
		return nil, err
	}
	counts, err := db.Table("agent_conversation_messages").
		Join("agent_conversations", "agent_conversations.id", "=", "agent_conversation_messages.conversation_id").
		WhereEq("agent_conversations.organization_id", tenant.Organization(ctx).ID).
		WhereNotNull("agent_conversation_messages.rating").
		Where("agent_conversation_messages.created_at", ">=", begins).
		Where("agent_conversation_messages.created_at", "<", begins.AddDate(0, 1, 0)).
		GroupBy("agent_conversations.user_id", "agent_conversation_messages.rating").
		SelectRaw("agent_conversations.user_id AS user_id, agent_conversation_messages.rating AS rating, COUNT(*) AS total").Get[struct {
		UserID int64
		Rating models.Rating
		Total  int64
	}](ctx)
	rated := map[int64]Rated{}
	for _, count := range counts {
		of := rated[count.UserID]
		if count.Rating == models.Good {
			of.Good = count.Total
		} else {
			of.Bad = count.Total
		}
		rated[count.UserID] = of
	}

	return rated, err
}
