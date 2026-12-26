package models

import (
	"context"
	"errors"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
)

// AuditAction is what somebody did.
type AuditAction string

const (
	SignedInAction   AuditAction = "signed_in"
	ViewedAction     AuditAction = "viewed"
	DownloadedAction AuditAction = "downloaded"
	SentAction       AuditAction = "sent" // by a subscription or an alert
	PublishedAction  AuditAction = "published"

	LinkOpened   AuditAction = "link_opened"
	LinkChanged  AuditAction = "link_changed"
	LinkClosed   AuditAction = "link_closed"
	ShareChanged AuditAction = "sharing_changed"
	TokenIssued  AuditAction = "embed_token_issued"
	TokenRevoked AuditAction = "embed_token_revoked"

	MemberInvited    AuditAction = "member_invited"
	InviteCancelled  AuditAction = "invitation_cancelled"
	MemberAdded      AuditAction = "member_added"
	MemberRole       AuditAction = "member_role_changed"
	MemberRemoved    AuditAction = "member_removed"
	MemberAttributed AuditAction = "member_attributes_changed"
	MemberMonitoring AuditAction = "member_monitoring_changed"
	SessionsEnded    AuditAction = "sessions_ended"
	FactorWasReset   AuditAction = "second_factor_reset"

	GroupCreated       AuditAction = "group_created"
	GroupChanged       AuditAction = "group_changed"
	GroupDeleted       AuditAction = "group_deleted"
	AccessChanged      AuditAction = "access_changed"
	DataRulesChanged   AuditAction = "data_rules_changed"
	ProtectionChanged  AuditAction = "data_protection_changed"
	SignInRulesChanged AuditAction = "sign_in_rules_changed"
	MailChanged        AuditAction = "mail_changed"
	SignOnChanged      AuditAction = "sign_on_changed"

	// ContentApplied is a set of files that changed the content, and ContentProposed one that
	// went to a branch of the repository.
	ContentApplied    AuditAction = "content_applied"
	ContentProposed   AuditAction = "content_proposed"
	RepositoryChanged AuditAction = "repository_changed"
	// SourceReplaced is when everything that read a connection began to read another one.
	SourceReplaced        AuditAction = "source_replaced"
	CustomerCreated       AuditAction = "customer_created"
	CustomerChanged       AuditAction = "customer_changed"
	CustomerArchived      AuditAction = "customer_archived"
	CustomerReopened      AuditAction = "customer_reopened"
	CustomerResumed       AuditAction = "customer_deliveries_resumed"
	CustomerDeleted       AuditAction = "customer_deleted"
	CustomerTeamChanged   AuditAction = "customer_team_changed"
	CustomerPersonAdded   AuditAction = "customer_person_added"
	CustomerPersonRemoved AuditAction = "customer_person_removed"
	CustomerContent       AuditAction = "customer_content_changed"
	CustomerDatabases     AuditAction = "customer_databases_changed"
	OverviewChanged       AuditAction = "customer_overview_changed"

	// WritingChanged is about the login that writes, and WriteTargetChanged about what it may
	// write and who may ask it to.
	WritingChanged     AuditAction = "writing_changed"
	WriteTargetChanged AuditAction = "write_target_changed"
	RowsWritten        AuditAction = "rows_written"
	ProcedureCalled    AuditAction = "procedure_called"
	WritingUndone      AuditAction = "writing_undone"

	// OwnCodeChanged is whether the cards may run code of the people, and CodeAllowed one that somebody
	// let run.
	OwnCodeChanged AuditAction = "own_code_changed"
	CodeAllowed    AuditAction = "card_code_allowed"

	SpaceCreated AuditAction = "space_created"
	SpaceBrought AuditAction = "space_brought"
	SpaceErased  AuditAction = "space_erased"

	BrandChanged AuditAction = "brand_changed"
	ThemeCreated AuditAction = "theme_created"
	ThemeChanged AuditAction = "theme_changed"
	ThemeDeleted AuditAction = "theme_deleted"

	TranslationsChanged AuditAction = "translations_changed"

	TemplateChosen  AuditAction = "template_chosen"
	TemplateApplied AuditAction = "template_applied"

	CommentShared AuditAction = "comment_shared"

	AssistantChanged AuditAction = "assistant_changed"
	ConversationRead AuditAction = "conversation_read"

	// An outlet is a table whose rows are kept at another service.
	OutletCreated AuditAction = "outlet_created"
	OutletChanged AuditAction = "outlet_changed"
	OutletDeleted AuditAction = "outlet_deleted"

	LakeAdded      AuditAction = "lake_table_added"
	LakeEdited     AuditAction = "lake_table_changed"
	LakeRemoved    AuditAction = "lake_table_removed"
	LakeLetIn      AuditAction = "lake_copy_published" // although a check held it
	LakeTurnedAway AuditAction = "lake_copy_discarded"
	LakeWentBack   AuditAction = "lake_table_went_back" // to a copy from before
	LakePersonGone AuditAction = "lake_person_erased"

	UploadDeleted AuditAction = "uploaded_table_deleted"

	LakePlanned     AuditAction = "lake_plan_proposed"
	LakePlanLetIn   AuditAction = "lake_plan_approved"
	LakePlanDropped AuditAction = "lake_plan_refused"

	TransformAdded   AuditAction = "transform_added"
	TransformEdited  AuditAction = "transform_changed"
	TransformRemoved AuditAction = "transform_removed"
	// PythonChanged is whether code of the people may make tables.
	PythonChanged AuditAction = "python_changed"

	// To more people than the ones who see what the table is made of.
	TransformOpened AuditAction = "transform_opened"
	TransformClosed AuditAction = "transform_closed"
	TimesChanged    AuditAction = "transform_schedule_changed"

	TransformPlanned     AuditAction = "transform_plan_proposed"
	TransformPlanLetIn   AuditAction = "transform_plan_approved"
	TransformPlanDropped AuditAction = "transform_plan_refused"

	// A post goes from PostConfirmed, by a person, to one of the other three.
	PostConfirmed     AuditAction = "post_confirmed"
	PostCancelled     AuditAction = "post_cancelled"
	PostWentOut       AuditAction = "post_published"
	PostDidNot        AuditAction = "post_failed"
	PostInDoubt       AuditAction = "post_unknown"
	PostResolved      AuditAction = "post_resolved" // a person said what became of it
	PostReviewed      AuditAction = "post_reviewed"
	PostLoginChanged  AuditAction = "post_account_changed"
	PostProfileChange AuditAction = "post_profile_changed"
	PostLinkOpened    AuditAction = "post_link_opened"
	PostLinkChanged   AuditAction = "post_link_changed"
	PostLinkClosed    AuditAction = "post_link_closed"

	// A change of the ads goes from AdConfirmed, by a person, to one of the next three.
	AdConfirmed      AuditAction = "ad_change_confirmed"
	AdChanged        AuditAction = "ad_changed"
	AdNotChanged     AuditAction = "ad_change_failed"
	AdInDoubt        AuditAction = "ad_change_unknown"
	AdResolved       AuditAction = "ad_change_resolved" // a person said what became of it
	AdProposed       AuditAction = "ad_change_proposed"
	AdDiscarded      AuditAction = "ad_change_discarded"
	AdAccountChanged AuditAction = "ad_account_changed"

	KeyCreated AuditAction = "key_created"
	KeyChanged AuditAction = "key_changed"
	KeyRevoked AuditAction = "key_revoked"
	AgentActed AuditAction = "agent_acted" // a program that came through MCP changed something
)

// AuditActions are all of them, in the order that people read them.
var AuditActions = []AuditAction{
	SignedInAction, ViewedAction, DownloadedAction, SentAction, PublishedAction,
	LinkOpened, LinkChanged, LinkClosed, ShareChanged, TokenIssued, TokenRevoked,
	MemberInvited, InviteCancelled, MemberAdded, MemberRole, MemberRemoved, MemberAttributed, MemberMonitoring, SessionsEnded, FactorWasReset,
	GroupCreated, GroupChanged, GroupDeleted, AccessChanged, DataRulesChanged, ProtectionChanged, SignInRulesChanged, MailChanged, SignOnChanged,
	CustomerCreated, CustomerChanged, CustomerArchived, CustomerReopened, CustomerResumed, CustomerDeleted,
	CustomerTeamChanged, CustomerPersonAdded, CustomerPersonRemoved, CustomerContent, CustomerDatabases, OverviewChanged,
	WritingChanged, WriteTargetChanged, RowsWritten, ProcedureCalled, WritingUndone, OwnCodeChanged, CodeAllowed, SpaceCreated, SpaceBrought, SpaceErased,
	BrandChanged, ThemeCreated, ThemeChanged, ThemeDeleted, TranslationsChanged,
	TemplateChosen, TemplateApplied, CommentShared,
	AssistantChanged, ConversationRead,
	OutletCreated, OutletChanged, OutletDeleted,
	LakeAdded, LakeEdited, LakeRemoved, LakeLetIn, LakeTurnedAway, LakeWentBack, LakePersonGone,
	LakePlanned, LakePlanLetIn, LakePlanDropped, UploadDeleted,
	TransformAdded, TransformEdited, TransformRemoved, PythonChanged,
	PostConfirmed, PostCancelled, PostWentOut, PostDidNot, PostInDoubt, PostResolved, PostReviewed, PostLoginChanged, PostProfileChange, PostLinkOpened, PostLinkChanged, PostLinkClosed,
	TransformOpened, TransformClosed, TimesChanged, TransformPlanned, TransformPlanLetIn, TransformPlanDropped,
	AdProposed, AdConfirmed, AdDiscarded, AdChanged, AdNotChanged, AdInDoubt, AdResolved, AdAccountChanged,
	KeyCreated, KeyChanged, KeyRevoked, AgentActed,
	ContentApplied, ContentProposed, RepositoryChanged, SourceReplaced,
}

// AuditEvent is one line of the trail. It is only ever added: package audit writes it, and
// what is older than the installation keeps is forgotten.
type AuditEvent struct {
	model.Model

	ID             int64       `json:"-"`
	OrganizationID int64       `json:"-"`
	UserID         *int64      `json:"-"` // nil for a visitor, a directory or the server
	UserName       *string     `json:"-"` // as it was
	Channel        Channel     `json:"-"`
	Action         AuditAction `json:"-"`
	SubjectKind    *string     `json:"-"`
	SubjectRef     *string     `json:"-"` // its public id
	SubjectName    *string     `json:"-"` // as it was
	Details        *string     `json:"-"` // JSON
	IPAddress      *string     `json:"-" db:"ip_address"`
	CreatedAt      time.Time   `json:"-"`

	User *User `json:"-" model:"belongs_to"`
}

func (e *AuditEvent) SetOrganization(id int64) { e.OrganizationID = id }

var errKept = errors.New("models: a line of the audit trail does not change")

func (*AuditEvent) Updating(context.Context, db.Values) error { return errKept }
func (*AuditEvent) Deleting(context.Context) error            { return errKept }
