// Wire types for the notifications feature: scheduled dashboard digests and
// widget threshold alerts. Both mirror the backend payloads exactly (camelCase
// on the wire, snake_case in the database).
import type { GaugeBlock, GoalKind } from '@/shared/blocks/types';

export type ScheduleKind = 'minutes' | 'hourly' | 'daily' | 'weekly' | 'monthly' | 'cron';

export interface Schedule {
  kind: ScheduleKind;
  /** 0-23, in `timezone`. */
  hour: number;
  /** 0 = Sunday … 6 = Saturday. Only of `weekly`. */
  weekday: number | null;
  /** 1-31. A shorter month uses its last day. */
  monthday: number | null;
  /** IANA identifier of the clocks that it follows. */
  timezone: string;
  /** Of `minutes`. */
  every?: number;
  /** Of `cron`: five fields. */
  cron?: string;
}

/** A group that something may be sent to. */
export interface RecipientGroup {
  ulid: string;
  name: string;
  people: number;
}

/** What a summary says now, and the names that it may have. */
export interface Said {
  text: string;
  missing: string[];
  tokens: { name: string; text: string }[];
}

/** Formats a digest can carry as real files. Slack and webhooks take none. */
export type AttachmentFormat = 'pdf' | 'csv' | 'xlsx';

/**
 * What the scheduled delivery contains: the tables (`digest`, the default and
 * what every pre-existing subscription is) or the AI-written insight report.
 * Anomaly detection itself is deterministic in both modes — only the narrative
 * needs a model, so a `digest` never depends on an AI key.
 */
export type SubscriptionMode = 'digest' | 'insight';

/** Knobs that only matter in `insight` mode, but are stored for both. */
export interface InsightOptions {
  /** Break an anomaly down by dimension to explain WHY it moved. */
  drill: boolean;
}

export interface SubscriptionDelivery {
  status: 'started' | 'accepted' | 'partial' | 'failed' | 'skipped';
  startedAt: string;
  finishedAt: string | null;
  reason?:
    | 'report'
    | 'access'
    | 'filters'
    | 'transport'
    | 'completion'
    | 'content'
    | 'unpublished'
    | 'no_destination'
    | 'empty'
    | 'disabled_channels'
    | null;
  accepted?: number;
  failed?: number;
  skipped?: number;
  renderedWidgets?: number;
  unavailableWidgets?: number;
  omittedWidgets?: number;
  attachmentWarnings?: number;
  /** Names in the summary that nothing had. */
  unsaid?: number;
  pdfFailed?: boolean;
  version?: number;
}

export interface DashboardSubscription {
  /** Whose databases it reads, where each customer has its own. */
  customer?: { ulid: string; name: string } | null;
  ulid: string;
  mode: SubscriptionMode;
  insight: InsightOptions;
  recipients: string[];
  /** Channel ULIDs. ADDITIVE to `recipients` — a subscription may use both. */
  channels: string[];
  /** ULIDs of groups: whoever is in them when it is sent gets it by email. */
  groups: string[];
  attachments: AttachmentFormat[];
  /** Values of filters of the dashboard, by their keys, in place of its own. */
  filters: Record<string, string>;
  /** The charts go as pictures. */
  charts: boolean;
  onlyWithRows: boolean;
  /** Of the email, in place of the name of the dashboard. */
  subject: string | null;
  replyTo: string | null;
  /** The text that opens the message. */
  summary: string | null;
  scheduleKind: ScheduleKind;
  /** 0-23, in `timezone`. */
  hour: number;
  /** 0 = Sunday … 6 = Saturday. Only set for `weekly`. */
  weekday: number | null;
  /** 1-31. A shorter month uses its last day. */
  monthday: number | null;
  /** IANA identifier the cadence is expressed in. */
  timezone: string;
  enabled: boolean;
  lastSentAt: string | null;
  delivery?: SubscriptionDelivery | null;
  needsAccessReview?: boolean;
  /** Server-computed next occurrence (ISO 8601, UTC). */
  nextRunAt: string;
  createdAt: string | null;
  updatedAt: string | null;
}

export interface SubscriptionPayload {
  customerUlid?: string | null;
  mode?: SubscriptionMode;
  insight?: InsightOptions;
  recipients: string[];
  channels: string[];
  groups: string[];
  attachments: AttachmentFormat[];
  filters: Record<string, string>;
  charts: boolean;
  onlyWithRows: boolean;
  subject: string | null;
  replyTo: string | null;
  summary: string | null;
  scheduleKind: ScheduleKind;
  hour: number;
  weekday?: number | null;
  monthday?: number | null;
  timezone: string;
  enabled?: boolean;
}

export type AlertOperator = 'gt' | 'gte' | 'lt' | 'lte' | 'eq';

export type AlertAggregation =
  'first' | 'max' | 'min' | 'sum' | 'percent_change' | 'age_hours' | 'rows' | 'goal' | 'of_goal';

export interface AlertEvaluation {
  status: 'started' | 'quiet' | 'accepted' | 'partial' | 'failed' | 'unavailable' | 'skipped';
  startedAt: string;
  finishedAt: string | null;
  reason?:
    | 'query'
    | 'access'
    | 'transport'
    | 'metric_unavailable'
    | 'numeric_unavailable'
    | 'percent_change_unavailable'
    | 'result_truncated'
    | 'sum_unavailable'
    | 'data_age_unavailable'
    | 'goal_unavailable'
    | 'data_age_future'
    | 'data_age_truncated';
  accepted?: number;
  failed?: number;
  skipped?: number;
}

export interface WidgetAlert {
  customer?: { ulid: string; name: string } | null;
  ulid: string;
  /** Result column (sql/model widgets) or chart series / KPI label. */
  metricPath: string;
  operator: AlertOperator;
  threshold: number;
  aggregation: AlertAggregation;
  recipients: string[];
  /** Channel ULIDs. ADDITIVE to `recipients` — an alert may use both. */
  channels: string[];
  groups: string[];
  schedule: Schedule;
  nextCheckAt: string | null;
  cooldownMinutes: number;
  /** It turns itself off after it tells somebody. */
  once: boolean;
  attachments: AttachmentFormat[];
  summary: string | null;
  enabled: boolean;
  lastTriggeredAt: string | null;
  needsAccessReview?: boolean;
  lastValue: number | null;
  evaluation?: AlertEvaluation | null;
  createdAt: string | null;
  updatedAt: string | null;
}

export interface AlertPayload {
  customerUlid?: string | null;
  metricPath: string;
  operator: AlertOperator;
  threshold: number;
  aggregation: AlertAggregation;
  recipients: string[];
  channels: string[];
  groups: string[];
  schedule: Schedule;
  cooldownMinutes: number;
  once: boolean;
  attachments: AttachmentFormat[];
  summary: string | null;
  enabled?: boolean;
}

export type AlertCondition = Pick<
  AlertPayload,
  'metricPath' | 'aggregation' | 'operator' | 'threshold' | 'customerUlid'
>;

/** A goal in one period, as the server sees it now. */
export interface GoalStanding extends NonNullable<GaugeBlock['pace']> {
  kind: GoalKind;
  target: number;
  from: string;
  to: string;
}

export interface AlertPreview {
  /** Each customer has its own numbers. */
  perCustomer?: boolean;
  goal?: GoalStanding;
  metrics: string[];
  dateMetrics?: string[];
  freshness?: { latestAt: string; evaluatedAt: string; unit: 'hours' };
  status: 'metrics' | 'ready' | 'unavailable';
  evaluatedAt: string;
  generatedAt: string | null;
  materializedAt: string | null;
  truncated: boolean;
  value?: number;
  conditionMet?: boolean;
  /** Only when there is a number to tell. */
  summary?: Said;
  comparison?: { previous: number; current: number; from: string; to: string };
  reason?:
    | 'metric_unavailable'
    | 'percent_change_unavailable'
    | 'result_truncated'
    | 'sum_unavailable'
    | 'numeric_unavailable'
    | 'data_age_unavailable'
    | 'goal_unavailable'
    | 'data_age_future'
    | 'data_age_truncated';
}

// ---- what a reader asked for themselves -----------------------------------

/** A dashboard that comes to the email of who asked, and to nobody else. */
export interface Following {
  attachments: AttachmentFormat[];
  filters: Record<string, string>;
  onlyWithRows: boolean;
  scheduleKind: ScheduleKind;
  hour: number;
  weekday: number | null;
  monthday: number | null;
  timezone: string;
  enabled: boolean;
  lastSentAt: string | null;
  delivery: SubscriptionDelivery | null;
}

export type FollowingPayload = Omit<Following, 'lastSentAt' | 'delivery'>;

export interface OwnAlert {
  ulid: string;
  widget: string;
  widgetName: string;
  metricPath: string;
  operator: AlertOperator;
  threshold: number;
  aggregation: AlertAggregation;
  cooldownMinutes: number;
  enabled: boolean;
  lastTriggeredAt: string | null;
  evaluation: AlertEvaluation | null;
}

export type OwnAlertPayload = Pick<
  OwnAlert,
  'widget' | 'metricPath' | 'operator' | 'threshold' | 'aggregation' | 'cooldownMinutes'
>;

export interface Notices {
  /** The only address that they go to. */
  email: string;
  subscription: Following | null;
  alerts: OwnAlert[];
  /** Of the files that the person may have with it. */
  formats: AttachmentFormat[];
}

// ---- notification channels -------------------------------------------------

export type ChannelType =
  'email' | 'slack' | 'slack_app' | 'telegram' | 'discord' | 'webhook' | 'whatsapp';

/**
 * A reusable delivery destination, org-scoped.
 *
 * The wire shape is asymmetric with the write payload, but only where a value
 * is a CREDENTIAL: a URL and a signing secret go in and never come back (an
 * incoming-webhook URL is a bearer token), while an email channel returns its
 * full `recipients` list — an address is not a secret inside the organization,
 * and making someone retype twenty of them to add one is the wrong tradeoff.
 */
export interface NotificationChannel {
  ulid: string;
  type: ChannelType;
  name: string;
  enabled: boolean;
  /** Redacted: mailbox list for email, the chat of a bot, host only for slack/webhook. */
  summary: string;
  hasSecret: boolean;
  /** Where a bot writes. */
  chat?: string;
  /** Email channels only — always empty for slack/webhook. */
  recipients: string[];
  recipientCount: number;
  lastDeliveryAt: string | null;
  lastError: string | null;
  lastErrorAt: string | null;
  createdAt: string | null;
  updatedAt: string | null;
}

/** Per-type config object. Only the keys of the channel's own type are read. */
export interface ChannelConfig extends Partial<Omit<WhatsAppForm, 'token' | 'secret'>> {
  recipients?: string[];
  url?: string;
  secret?: string;
  /** Webhook only: ask the server for a freshly generated signing secret. */
  rotateSecret?: boolean;
  /** Of a bot. Omitted keeps the stored one. */
  token?: string;
  chat?: string;
}

export interface ChannelPayload {
  type: ChannelType;
  name: string;
  config: ChannelConfig;
  enabled?: boolean;
}

/**
 * A created/updated channel, plus the signing secret WHEN the server just
 * generated one. It is returned exactly once — nothing can read it back.
 */
export type ChannelWithSecret = NotificationChannel & { secret?: string };

/** Outcome of a real test delivery — a result, never an error response. */
export interface ChannelTestResult {
  ok: boolean;
  error: string | null;
  channel: NotificationChannel;
}

export const SCHEDULE_KINDS: ScheduleKind[] = ['hourly', 'daily', 'weekly', 'monthly'];
export const ALERT_SCHEDULES: ScheduleKind[] = [
  'minutes',
  'hourly',
  'daily',
  'weekly',
  'monthly',
  'cron',
];
export const SUBSCRIPTION_MODES: SubscriptionMode[] = ['digest', 'insight'];
export const ALERT_OPERATORS: AlertOperator[] = ['gt', 'gte', 'lt', 'lte', 'eq'];
export const ALERT_AGGREGATIONS: AlertAggregation[] = [
  'first',
  'max',
  'min',
  'sum',
  'percent_change',
  'age_hours',
  'rows',
  'goal',
  'of_goal',
];
export const CHANNEL_TYPES: ChannelType[] = [
  'email',
  'slack',
  'slack_app',
  'telegram',
  'discord',
  'whatsapp',
  'webhook',
];

export interface WhatsAppPerson {
  /** With the country, as +5511987654321. */
  phone: string;
  name: string;
  /** How the person agreed to get the messages. */
  how: string;
  /** Asked to stop on WhatsApp, and only they can undo it. */
  stopped?: boolean;
}

export interface WhatsAppForm {
  number: string;
  business: string;
  token: string;
  secret: string;
  template: string;
  language: string;
  /** What goes in each variable of the template, in their order. */
  values: string[];
  people: WhatsAppPerson[];
}

export interface WhatsAppDetails extends Omit<WhatsAppForm, 'token' | 'secret'> {
  callbackUrl: string;
  verifyToken: string;
  /** The service has reached this server. Nothing is sent before it. */
  heard: boolean;
  sentToday: number;
  dailyLimit: number;
}

export interface WhatsAppTemplate {
  name: string;
  language: string;
  category: string;
  body: string;
  footer: string;
  variables: string[];
  named: boolean;
  /** Why it cannot be chosen, or empty. */
  problem: '' | 'not_approved' | 'has_media' | 'no_way_out' | 'other_use';
}

export interface WhatsAppTemplates {
  templates: WhatsAppTemplate[];
  fills: string[];
  dailyLimit: number;
}

/** What a chat asks for, besides an address. A secret is never shown again. */
export interface ChatField {
  name: 'token' | 'chat' | 'url';
  secret: boolean;
  placeholder: string;
}

export const CHAT_FIELDS: Partial<Record<ChannelType, ChatField[]>> = {
  slack_app: [
    { name: 'token', secret: true, placeholder: 'xoxb-…' },
    { name: 'chat', secret: false, placeholder: '#sales' },
  ],
  telegram: [
    { name: 'token', secret: true, placeholder: '123456789:AAH…' },
    { name: 'chat', secret: false, placeholder: '-1001234567890' },
  ],
  discord: [{ name: 'url', secret: true, placeholder: 'https://discord.com/api/webhooks/…' }],
};
export const ATTACHMENT_FORMATS: AttachmentFormat[] = ['pdf', 'csv', 'xlsx'];
/** One widget has no pages. */
export const TABLE_FORMATS: AttachmentFormat[] = ['csv', 'xlsx'];
