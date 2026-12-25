-- Written by record-migrations.php. Do not edit.

-- migration: 0001_01_00_000000_create_organizations_table
create table "organizations" ("id" bigserial not null primary key, "ulid" char(26) not null, "name" varchar(255) not null, "slug" varchar(255) not null, "plan_code" varchar(32) not null default 'free', "settings" json null, "trial_ends_at" timestamp(0) without time zone null, "created_at" timestamp(0) without time zone null, "updated_at" timestamp(0) without time zone null, "deleted_at" timestamp(0) without time zone null);
alter table "organizations" add constraint "organizations_ulid_unique" unique ("ulid");
alter table "organizations" add constraint "organizations_slug_unique" unique ("slug");

-- migration: 0001_01_01_000000_create_users_table
create table "users" ("id" bigserial not null primary key, "ulid" char(26) not null, "name" varchar(255) not null, "email" varchar(255) not null, "email_verified_at" timestamp(0) without time zone null, "password" varchar(255) not null, "current_organization_id" bigint null, "locale" varchar(8) not null default 'en', "remember_token" varchar(100) null, "created_at" timestamp(0) without time zone null, "updated_at" timestamp(0) without time zone null);
alter table "users" add constraint "users_current_organization_id_foreign" foreign key ("current_organization_id") references "organizations" ("id") on delete set null;
alter table "users" add constraint "users_ulid_unique" unique ("ulid");
alter table "users" add constraint "users_email_unique" unique ("email");
create table "organization_user" ("id" bigserial not null primary key, "organization_id" bigint not null, "user_id" bigint not null, "role" varchar(16) not null, "invited_at" timestamp(0) without time zone null, "joined_at" timestamp(0) without time zone null, "created_at" timestamp(0) without time zone null, "updated_at" timestamp(0) without time zone null);
alter table "organization_user" add constraint "organization_user_organization_id_foreign" foreign key ("organization_id") references "organizations" ("id") on delete cascade;
alter table "organization_user" add constraint "organization_user_user_id_foreign" foreign key ("user_id") references "users" ("id") on delete cascade;
alter table "organization_user" add constraint "organization_user_organization_id_user_id_unique" unique ("organization_id", "user_id");
create table "password_reset_tokens" ("email" varchar(255) not null, "token" varchar(255) not null, "created_at" timestamp(0) without time zone null);
alter table "password_reset_tokens" add primary key ("email");
create table "sessions" ("id" varchar(255) not null, "user_id" bigint null, "ip_address" varchar(45) null, "user_agent" text null, "payload" text not null, "last_activity" integer not null);
alter table "sessions" add primary key ("id");
create index "sessions_user_id_index" on "sessions" ("user_id");
create index "sessions_last_activity_index" on "sessions" ("last_activity");

-- migration: 0001_01_01_000001_create_cache_table
create table "cache" ("key" varchar(255) not null, "value" text not null, "expiration" bigint not null);
alter table "cache" add primary key ("key");
create index "cache_expiration_index" on "cache" ("expiration");
create table "cache_locks" ("key" varchar(255) not null, "owner" varchar(255) not null, "expiration" bigint not null);
alter table "cache_locks" add primary key ("key");
create index "cache_locks_expiration_index" on "cache_locks" ("expiration");

-- migration: 0001_01_01_000002_create_jobs_table
create table "jobs" ("id" bigserial not null primary key, "queue" varchar(255) not null, "payload" text not null, "attempts" smallint not null, "reserved_at" integer null, "available_at" integer not null, "created_at" integer not null);
create index "jobs_queue_index" on "jobs" ("queue");
create table "job_batches" ("id" varchar(255) not null, "name" varchar(255) not null, "total_jobs" integer not null, "pending_jobs" integer not null, "failed_jobs" integer not null, "failed_job_ids" text not null, "options" text null, "cancelled_at" integer null, "created_at" integer not null, "finished_at" integer null);
alter table "job_batches" add primary key ("id");
create table "failed_jobs" ("id" bigserial not null primary key, "uuid" varchar(255) not null, "connection" varchar(255) not null, "queue" varchar(255) not null, "payload" text not null, "exception" text not null, "failed_at" timestamp(0) without time zone not null default CURRENT_TIMESTAMP);
create index "failed_jobs_connection_queue_failed_at_index" on "failed_jobs" ("connection", "queue", "failed_at");
alter table "failed_jobs" add constraint "failed_jobs_uuid_unique" unique ("uuid");

-- migration: 2026_08_16_000100_create_data_source_tables
create table "data_sources" ("id" bigserial not null primary key, "ulid" char(26) not null, "organization_id" bigint not null, "name" varchar(255) not null, "engine" varchar(16) not null, "mode" varchar(16) not null default 'direct', "host" varchar(255) null, "port" integer null, "database" varchar(255) null, "username" varchar(255) null, "password" text null, "ssh_host" varchar(255) null, "ssh_port" integer null, "ssh_user" varchar(255) null, "ssh_password" text null, "ssh_private_key" text null, "ssh_use_key" boolean not null default '0', "read_only" boolean not null default '1', "options" json null, "status" varchar(16) not null default 'unknown', "server_version" varchar(255) null, "last_checked_at" timestamp(0) without time zone null, "created_by" bigint null, "created_at" timestamp(0) without time zone null, "updated_at" timestamp(0) without time zone null, "deleted_at" timestamp(0) without time zone null);
alter table "data_sources" add constraint "data_sources_organization_id_foreign" foreign key ("organization_id") references "organizations" ("id") on delete cascade;
alter table "data_sources" add constraint "data_sources_created_by_foreign" foreign key ("created_by") references "users" ("id") on delete set null;
create index "data_sources_organization_id_name_index" on "data_sources" ("organization_id", "name");
alter table "data_sources" add constraint "data_sources_ulid_unique" unique ("ulid");
create table "data_source_schemas" ("id" bigserial not null primary key, "data_source_id" bigint not null, "schema_json" text not null, "tables_count" integer not null default '0', "introspected_at" timestamp(0) without time zone null, "created_at" timestamp(0) without time zone null, "updated_at" timestamp(0) without time zone null);
alter table "data_source_schemas" add constraint "data_source_schemas_data_source_id_foreign" foreign key ("data_source_id") references "data_sources" ("id") on delete cascade;
alter table "data_source_schemas" add constraint "data_source_schemas_data_source_id_unique" unique ("data_source_id");
create table "query_runs" ("id" bigserial not null primary key, "organization_id" bigint not null, "data_source_id" bigint not null, "widget_id" bigint null, "dashboard_id" bigint null, "dataset_id" bigint null, "source" varchar(16) not null, "user_id" bigint null, "embed_jti" varchar(255) null, "sql" text not null, "bindings_count" integer not null default '0', "status" varchar(8) not null, "row_count" integer null, "exec_ms" integer null, "cache_hit" boolean not null default '0', "error" text null, "created_at" timestamp(0) without time zone null);
create index "query_runs_organization_id_created_at_index" on "query_runs" ("organization_id", "created_at");
create index "query_runs_organization_id_index" on "query_runs" ("organization_id");
create index "query_runs_data_source_id_index" on "query_runs" ("data_source_id");

-- migration: 2026_08_16_000200_create_widget_tables
create table "widgets" ("id" bigserial not null primary key, "ulid" char(26) not null, "organization_id" bigint not null, "dataset_id" bigint null, "data_source_id" bigint not null, "kind" varchar(8) not null, "name" varchar(255) not null, "description" text null, "spec" json not null, "spec_hash" char(40) not null, "created_by" bigint null, "created_at" timestamp(0) without time zone null, "updated_at" timestamp(0) without time zone null, "deleted_at" timestamp(0) without time zone null);
alter table "widgets" add constraint "widgets_organization_id_foreign" foreign key ("organization_id") references "organizations" ("id") on delete cascade;
alter table "widgets" add constraint "widgets_data_source_id_foreign" foreign key ("data_source_id") references "data_sources" ("id") on delete cascade;
alter table "widgets" add constraint "widgets_created_by_foreign" foreign key ("created_by") references "users" ("id") on delete set null;
create index "widgets_organization_id_kind_index" on "widgets" ("organization_id", "kind");
alter table "widgets" add constraint "widgets_ulid_unique" unique ("ulid");

-- migration: 2026_08_16_000300_create_dashboard_tables
create table "dashboards" ("id" bigserial not null primary key, "ulid" char(26) not null, "organization_id" bigint not null, "name" varchar(255) not null, "slug" varchar(255) not null, "description" text null, "layout_json" json not null default '[]', "filters_json" json not null default '[]', "published_version_id" bigint null, "published_at" timestamp(0) without time zone null, "draft_updated_at" timestamp(0) without time zone null, "created_by" bigint null, "created_at" timestamp(0) without time zone null, "updated_at" timestamp(0) without time zone null, "deleted_at" timestamp(0) without time zone null);
alter table "dashboards" add constraint "dashboards_organization_id_foreign" foreign key ("organization_id") references "organizations" ("id") on delete cascade;
alter table "dashboards" add constraint "dashboards_created_by_foreign" foreign key ("created_by") references "users" ("id") on delete set null;
alter table "dashboards" add constraint "dashboards_organization_id_slug_unique" unique ("organization_id", "slug");
create index "dashboards_organization_id_name_index" on "dashboards" ("organization_id", "name");
alter table "dashboards" add constraint "dashboards_ulid_unique" unique ("ulid");

-- migration: 2026_08_16_000400_create_dataset_tables
create table "datasets" ("id" bigserial not null primary key, "ulid" char(26) not null, "organization_id" bigint not null, "data_source_id" bigint not null, "name" varchar(255) not null, "slug" varchar(255) not null, "description" text null, "definition" json not null, "definition_hash" char(40) not null, "version" integer not null default '1', "status" varchar(16) not null default 'draft', "created_by" bigint null, "created_at" timestamp(0) without time zone null, "updated_at" timestamp(0) without time zone null, "deleted_at" timestamp(0) without time zone null);
alter table "datasets" add constraint "datasets_organization_id_foreign" foreign key ("organization_id") references "organizations" ("id") on delete cascade;
alter table "datasets" add constraint "datasets_data_source_id_foreign" foreign key ("data_source_id") references "data_sources" ("id") on delete cascade;
alter table "datasets" add constraint "datasets_created_by_foreign" foreign key ("created_by") references "users" ("id") on delete set null;
create index "datasets_organization_id_index" on "datasets" ("organization_id");
alter table "datasets" add constraint "datasets_organization_id_slug_unique" unique ("organization_id", "slug");
alter table "datasets" add constraint "datasets_ulid_unique" unique ("ulid");
create index "datasets_definition_hash_index" on "datasets" ("definition_hash");
alter table "widgets" add constraint "widgets_dataset_id_foreign" foreign key ("dataset_id") references "datasets" ("id") on delete set null;

-- migration: 2026_08_16_000500_create_dashboard_version_tables
create table "dashboard_versions" ("id" bigserial not null primary key, "ulid" char(26) not null, "dashboard_id" bigint not null, "version" integer not null, "snapshot" json not null, "content_hash" char(40) not null, "source" varchar(16) not null default 'publish', "notes" text null, "created_by" bigint null, "created_at" timestamp(0) without time zone null);
alter table "dashboard_versions" add constraint "dashboard_versions_dashboard_id_foreign" foreign key ("dashboard_id") references "dashboards" ("id") on delete cascade;
alter table "dashboard_versions" add constraint "dashboard_versions_created_by_foreign" foreign key ("created_by") references "users" ("id") on delete set null;
alter table "dashboard_versions" add constraint "dashboard_versions_dashboard_id_version_unique" unique ("dashboard_id", "version");
create index "dashboard_versions_dashboard_id_content_hash_index" on "dashboard_versions" ("dashboard_id", "content_hash");
alter table "dashboard_versions" add constraint "dashboard_versions_ulid_unique" unique ("ulid");
create table "dashboard_shares" ("id" bigserial not null primary key, "ulid" char(26) not null, "dashboard_id" bigint not null, "mode" varchar(16) not null, "token_hash" char(64) null, "allowed_origins" json null, "allow_params" json null, "expires_at" timestamp(0) without time zone null, "created_by" bigint null, "created_at" timestamp(0) without time zone null, "updated_at" timestamp(0) without time zone null);
alter table "dashboard_shares" add constraint "dashboard_shares_dashboard_id_foreign" foreign key ("dashboard_id") references "dashboards" ("id") on delete cascade;
alter table "dashboard_shares" add constraint "dashboard_shares_created_by_foreign" foreign key ("created_by") references "users" ("id") on delete set null;
create index "dashboard_shares_dashboard_id_mode_index" on "dashboard_shares" ("dashboard_id", "mode");
alter table "dashboard_shares" add constraint "dashboard_shares_ulid_unique" unique ("ulid");
alter table "dashboard_shares" add constraint "dashboard_shares_token_hash_unique" unique ("token_hash");
create table "embed_tokens" ("id" bigserial not null primary key, "jti" char(26) not null, "organization_id" bigint not null, "dashboard_id" bigint not null, "dashboard_version_id" bigint null, "subject" varchar(255) null, "params_json" json null, "allow_json" json null, "issued_by" bigint null, "expires_at" timestamp(0) without time zone not null, "revoked_at" timestamp(0) without time zone null, "last_used_at" timestamp(0) without time zone null, "created_at" timestamp(0) without time zone null);
alter table "embed_tokens" add constraint "embed_tokens_organization_id_foreign" foreign key ("organization_id") references "organizations" ("id") on delete cascade;
alter table "embed_tokens" add constraint "embed_tokens_dashboard_id_foreign" foreign key ("dashboard_id") references "dashboards" ("id") on delete cascade;
alter table "embed_tokens" add constraint "embed_tokens_dashboard_version_id_foreign" foreign key ("dashboard_version_id") references "dashboard_versions" ("id") on delete set null;
alter table "embed_tokens" add constraint "embed_tokens_issued_by_foreign" foreign key ("issued_by") references "users" ("id") on delete set null;
alter table "embed_tokens" add constraint "embed_tokens_jti_unique" unique ("jti");
create index "embed_tokens_expires_at_index" on "embed_tokens" ("expires_at");
alter table "dashboards" add constraint "dashboards_published_version_id_foreign" foreign key ("published_version_id") references "dashboard_versions" ("id") on delete set null;

-- migration: 2026_08_16_000600_create_user_llm_keys_table
create table "user_llm_keys" ("id" bigserial not null primary key, "user_id" bigint not null, "provider" varchar(32) not null, "encrypted_key" text null, "key_suffix" varchar(8) not null default '', "default_model" varchar(120) null, "created_at" timestamp(0) without time zone null, "updated_at" timestamp(0) without time zone null);
alter table "user_llm_keys" add constraint "user_llm_keys_user_id_foreign" foreign key ("user_id") references "users" ("id") on delete cascade;
create index "user_llm_keys_user_id_index" on "user_llm_keys" ("user_id");
alter table "user_llm_keys" add constraint "user_llm_keys_user_id_provider_unique" unique ("user_id", "provider");

-- migration: 2026_08_16_000700_add_refresh_interval_to_dashboards_table
alter table "dashboards" add column "refresh_interval_s" integer null;

-- migration: 2026_08_16_122629_create_personal_access_tokens_table
create table "personal_access_tokens" ("id" bigserial not null primary key, "tokenable_type" varchar(255) not null, "tokenable_id" bigint not null, "name" text not null, "token" varchar(64) not null, "abilities" text null, "last_used_at" timestamp(0) without time zone null, "expires_at" timestamp(0) without time zone null, "created_at" timestamp(0) without time zone null, "updated_at" timestamp(0) without time zone null);
create index "personal_access_tokens_tokenable_type_tokenable_id_index" on "personal_access_tokens" ("tokenable_type", "tokenable_id");
alter table "personal_access_tokens" add constraint "personal_access_tokens_token_unique" unique ("token");
create index "personal_access_tokens_expires_at_index" on "personal_access_tokens" ("expires_at");

-- migration: 2026_08_16_203034_create_agent_conversations_table
create table "agent_conversations" ("id" varchar(36) not null, "participant_type" varchar(255) null, "participant_id" bigint null, "title" varchar(255) not null, "created_at" timestamp(0) without time zone null, "updated_at" timestamp(0) without time zone null);
create index "participant_updated_at_index" on "agent_conversations" ("participant_type", "participant_id", "updated_at");
alter table "agent_conversations" add primary key ("id");
create table "agent_conversation_messages" ("id" varchar(36) not null, "conversation_id" varchar(36) not null, "participant_type" varchar(255) null, "participant_id" bigint null, "agent" varchar(255) not null, "role" varchar(25) not null, "content" text not null, "attachments" text not null, "tool_calls" text not null, "tool_results" text not null, "usage" text not null, "meta" text not null, "approval_state" text null, "created_at" timestamp(0) without time zone null, "updated_at" timestamp(0) without time zone null);
create index "conversation_index" on "agent_conversation_messages" ("conversation_id", "participant_type", "participant_id", "updated_at");
create index "participant_index" on "agent_conversation_messages" ("participant_type", "participant_id");
alter table "agent_conversation_messages" add primary key ("id");
create index "agent_conversation_messages_conversation_id_index" on "agent_conversation_messages" ("conversation_id");

-- migration: 2026_08_16_210000_add_organization_id_to_agent_conversations_table
alter table "agent_conversations" add column "organization_id" bigint null;
alter table "agent_conversations" add constraint "agent_conversations_organization_id_foreign" foreign key ("organization_id") references "organizations" ("id") on delete set null;

-- migration: 2026_08_16_220000_create_notification_tables
create table "dashboard_subscriptions" ("id" bigserial not null primary key, "ulid" char(26) not null, "organization_id" bigint not null, "dashboard_id" bigint not null, "recipients" json not null, "schedule_kind" varchar(8) not null, "hour" smallint not null, "weekday" smallint null, "monthday" smallint null, "timezone" varchar(64) not null default 'UTC', "enabled" boolean not null default '1', "last_sent_at" timestamp(0) without time zone null, "created_by" bigint null, "created_at" timestamp(0) without time zone null, "updated_at" timestamp(0) without time zone null, "deleted_at" timestamp(0) without time zone null);
alter table "dashboard_subscriptions" add constraint "dashboard_subscriptions_organization_id_foreign" foreign key ("organization_id") references "organizations" ("id") on delete cascade;
alter table "dashboard_subscriptions" add constraint "dashboard_subscriptions_dashboard_id_foreign" foreign key ("dashboard_id") references "dashboards" ("id") on delete cascade;
alter table "dashboard_subscriptions" add constraint "dashboard_subscriptions_created_by_foreign" foreign key ("created_by") references "users" ("id") on delete set null;
create index "dashboard_subscriptions_enabled_schedule_kind_index" on "dashboard_subscriptions" ("enabled", "schedule_kind");
create index "dashboard_subscriptions_organization_id_dashboard_id_index" on "dashboard_subscriptions" ("organization_id", "dashboard_id");
alter table "dashboard_subscriptions" add constraint "dashboard_subscriptions_ulid_unique" unique ("ulid");
create table "widget_alerts" ("id" bigserial not null primary key, "ulid" char(26) not null, "organization_id" bigint not null, "widget_id" bigint not null, "metric_path" varchar(255) not null, "operator" varchar(3) not null, "threshold" decimal(20, 6) not null, "aggregation" varchar(5) not null default 'first', "recipients" json not null, "cooldown_minutes" smallint not null default '60', "enabled" boolean not null default '1', "last_triggered_at" timestamp(0) without time zone null, "last_value" decimal(20, 6) null, "created_by" bigint null, "created_at" timestamp(0) without time zone null, "updated_at" timestamp(0) without time zone null, "deleted_at" timestamp(0) without time zone null);
alter table "widget_alerts" add constraint "widget_alerts_organization_id_foreign" foreign key ("organization_id") references "organizations" ("id") on delete cascade;
alter table "widget_alerts" add constraint "widget_alerts_widget_id_foreign" foreign key ("widget_id") references "widgets" ("id") on delete cascade;
alter table "widget_alerts" add constraint "widget_alerts_created_by_foreign" foreign key ("created_by") references "users" ("id") on delete set null;
create index "widget_alerts_enabled_index" on "widget_alerts" ("enabled");
create index "widget_alerts_organization_id_widget_id_index" on "widget_alerts" ("organization_id", "widget_id");
alter table "widget_alerts" add constraint "widget_alerts_ulid_unique" unique ("ulid");

-- migration: 2026_08_16_231500_create_collections_table
create table "collections" ("id" bigserial not null primary key, "ulid" char(26) not null, "organization_id" bigint not null, "name" varchar(120) not null, "slug" varchar(255) not null, "description" text null, "color" varchar(16) null, "created_by" bigint null, "created_at" timestamp(0) without time zone null, "updated_at" timestamp(0) without time zone null, "deleted_at" timestamp(0) without time zone null);
alter table "collections" add constraint "collections_organization_id_foreign" foreign key ("organization_id") references "organizations" ("id") on delete cascade;
alter table "collections" add constraint "collections_created_by_foreign" foreign key ("created_by") references "users" ("id") on delete set null;
alter table "collections" add constraint "collections_organization_id_slug_unique" unique ("organization_id", "slug");
create index "collections_organization_id_name_index" on "collections" ("organization_id", "name");
alter table "collections" add constraint "collections_ulid_unique" unique ("ulid");
alter table "dashboards" add column "collection_id" bigint null;
alter table "dashboards" add constraint "dashboards_collection_id_foreign" foreign key ("collection_id") references "collections" ("id") on delete set null;
alter table "widgets" add column "collection_id" bigint null;
alter table "widgets" add constraint "widgets_collection_id_foreign" foreign key ("collection_id") references "collections" ("id") on delete set null;
alter table "datasets" add column "collection_id" bigint null;
alter table "datasets" add constraint "datasets_collection_id_foreign" foreign key ("collection_id") references "collections" ("id") on delete set null;

-- migration: 2026_08_16_235000_create_organization_invitations_table
create table "organization_invitations" ("id" bigserial not null primary key, "ulid" char(26) not null, "organization_id" bigint not null, "email" varchar(255) not null, "role" varchar(16) not null, "token" char(64) not null, "invited_by" bigint null, "expires_at" timestamp(0) without time zone not null, "accepted_at" timestamp(0) without time zone null, "created_at" timestamp(0) without time zone null, "updated_at" timestamp(0) without time zone null);
alter table "organization_invitations" add constraint "organization_invitations_organization_id_foreign" foreign key ("organization_id") references "organizations" ("id") on delete cascade;
alter table "organization_invitations" add constraint "organization_invitations_invited_by_foreign" foreign key ("invited_by") references "users" ("id") on delete set null;
create index "organization_invitations_organization_id_email_index" on "organization_invitations" ("organization_id", "email");
create index "organization_invitations_email_accepted_at_index" on "organization_invitations" ("email", "accepted_at");
alter table "organization_invitations" add constraint "organization_invitations_ulid_unique" unique ("ulid");
alter table "organization_invitations" add constraint "organization_invitations_token_unique" unique ("token");

-- migration: 2026_08_17_000100_add_timezone_to_organizations_table
alter table "organizations" add column "timezone" varchar(64) null;

-- migration: 2026_08_17_000100_create_access_grants_table
alter table "data_sources" add column "restricted" boolean not null default '0';
alter table "collections" add column "restricted" boolean not null default '0';
create table "access_grants" ("id" bigserial not null primary key, "organization_id" bigint not null, "subject_type" varchar(16) not null, "subject_id" bigint not null, "user_id" bigint not null, "created_by" bigint null, "created_at" timestamp(0) without time zone null, "updated_at" timestamp(0) without time zone null);
alter table "access_grants" add constraint "access_grants_organization_id_foreign" foreign key ("organization_id") references "organizations" ("id") on delete cascade;
alter table "access_grants" add constraint "access_grants_user_id_foreign" foreign key ("user_id") references "users" ("id") on delete cascade;
alter table "access_grants" add constraint "access_grants_created_by_foreign" foreign key ("created_by") references "users" ("id") on delete set null;
alter table "access_grants" add constraint "access_grants_subject_type_subject_id_user_id_unique" unique ("subject_type", "subject_id", "user_id");
create index "access_grants_organization_id_user_id_subject_type_index" on "access_grants" ("organization_id", "user_id", "subject_type");

-- migration: 2026_08_17_000100_create_public_links_table
create table "public_links" ("id" bigserial not null primary key, "organization_id" bigint not null, "dashboard_id" bigint not null, "token" char(64) not null, "enabled" boolean not null default '1', "created_by" bigint null, "revoked_at" timestamp(0) without time zone null, "created_at" timestamp(0) without time zone null, "updated_at" timestamp(0) without time zone null);
alter table "public_links" add constraint "public_links_organization_id_foreign" foreign key ("organization_id") references "organizations" ("id") on delete cascade;
alter table "public_links" add constraint "public_links_dashboard_id_foreign" foreign key ("dashboard_id") references "dashboards" ("id") on delete cascade;
alter table "public_links" add constraint "public_links_created_by_foreign" foreign key ("created_by") references "users" ("id") on delete set null;
create index "public_links_dashboard_id_revoked_at_index" on "public_links" ("dashboard_id", "revoked_at");
alter table "public_links" add constraint "public_links_token_unique" unique ("token");

-- migration: 2026_08_17_001200_create_sql_snippets_table
create table "sql_snippets" ("id" bigserial not null primary key, "ulid" char(26) not null, "organization_id" bigint not null, "name" varchar(80) not null, "description" text null, "sql" text not null, "created_by" bigint null, "created_at" timestamp(0) without time zone null, "updated_at" timestamp(0) without time zone null, "deleted_at" timestamp(0) without time zone null);
alter table "sql_snippets" add constraint "sql_snippets_organization_id_foreign" foreign key ("organization_id") references "organizations" ("id") on delete cascade;
alter table "sql_snippets" add constraint "sql_snippets_created_by_foreign" foreign key ("created_by") references "users" ("id") on delete set null;
alter table "sql_snippets" add constraint "sql_snippets_organization_id_name_unique" unique ("organization_id", "name");
create index "sql_snippets_organization_id_updated_at_index" on "sql_snippets" ("organization_id", "updated_at");
alter table "sql_snippets" add constraint "sql_snippets_ulid_unique" unique ("ulid");

-- migration: 2026_08_17_010000_create_usage_events_table
create table "usage_events" ("id" bigserial not null primary key, "organization_id" bigint not null, "user_id" bigint null, "channel" varchar(16) not null, "kind" varchar(32) not null, "subject_type" varchar(16) not null, "subject_id" bigint not null, "occurred_at" timestamp(0) without time zone not null, "meta" json null);
alter table "usage_events" add constraint "usage_events_organization_id_foreign" foreign key ("organization_id") references "organizations" ("id") on delete cascade;
alter table "usage_events" add constraint "usage_events_user_id_foreign" foreign key ("user_id") references "users" ("id") on delete set null;
create index "usage_events_organization_id_occurred_at_index" on "usage_events" ("organization_id", "occurred_at");
create index "usage_events_occurred_at_index" on "usage_events" ("occurred_at");
create index "usage_events_organization_id_kind_subject_type_subject_id_index" on "usage_events" ("organization_id", "kind", "subject_type", "subject_id");

-- migration: 2026_08_18_000100_create_mcp_access_tables
create table "mcp_access_tokens" ("id" bigserial not null primary key, "organization_id" bigint not null, "created_by" bigint null, "name" varchar(255) not null, "token_prefix" varchar(16) not null, "token_hash" char(64) not null, "allowed_tools" json null, "last_used_at" timestamp(0) without time zone null, "revoked_at" timestamp(0) without time zone null, "expires_at" timestamp(0) without time zone null, "created_at" timestamp(0) without time zone null, "updated_at" timestamp(0) without time zone null);
alter table "mcp_access_tokens" add constraint "mcp_access_tokens_organization_id_foreign" foreign key ("organization_id") references "organizations" ("id") on delete cascade;
alter table "mcp_access_tokens" add constraint "mcp_access_tokens_created_by_foreign" foreign key ("created_by") references "users" ("id") on delete set null;
create index "mcp_access_tokens_organization_id_revoked_at_index" on "mcp_access_tokens" ("organization_id", "revoked_at");
create index "mcp_access_tokens_token_prefix_index" on "mcp_access_tokens" ("token_prefix");
alter table "mcp_access_tokens" add constraint "mcp_access_tokens_token_hash_unique" unique ("token_hash");
create index "mcp_access_tokens_expires_at_index" on "mcp_access_tokens" ("expires_at");
create table "mcp_access_logs" ("id" bigserial not null primary key, "token_id" bigint not null, "organization_id" bigint not null, "tool" varchar(64) not null, "ok" boolean not null default '1', "duration_ms" integer null, "error_code" varchar(64) null, "args_summary" text null, "created_at" timestamp(0) without time zone null);
alter table "mcp_access_logs" add constraint "mcp_access_logs_token_id_foreign" foreign key ("token_id") references "mcp_access_tokens" ("id") on delete cascade;
alter table "mcp_access_logs" add constraint "mcp_access_logs_organization_id_foreign" foreign key ("organization_id") references "organizations" ("id") on delete cascade;
create index "mcp_access_logs_token_id_created_at_index" on "mcp_access_logs" ("token_id", "created_at");
create index "mcp_access_logs_tool_index" on "mcp_access_logs" ("tool");
create index "mcp_access_logs_created_at_index" on "mcp_access_logs" ("created_at");

-- migration: 2026_08_18_120001_add_cache_policies
alter table "organizations" add column "cache_policy" json null;
alter table "data_sources" add column "cache_policy" json null;
alter table "dashboards" add column "cache_policy" json null;
alter table "dashboards" add column "cache_warmed_at" timestamp(0) without time zone null;

-- migration: 2026_08_18_120002_create_dashboard_cache_stats_table
create table "dashboard_cache_stats" ("id" bigserial not null primary key, "organization_id" bigint not null, "dashboard_id" bigint not null, "day" date not null, "hits" bigint not null default '0', "misses" bigint not null default '0', "render_ms" bigint not null default '0', "created_at" timestamp(0) without time zone null, "updated_at" timestamp(0) without time zone null);
alter table "dashboard_cache_stats" add constraint "dashboard_cache_stats_organization_id_foreign" foreign key ("organization_id") references "organizations" ("id") on delete cascade;
alter table "dashboard_cache_stats" add constraint "dashboard_cache_stats_bucket" unique ("organization_id", "dashboard_id", "day");
create index "dashboard_cache_stats_day_index" on "dashboard_cache_stats" ("day");

-- migration: 2026_08_18_120003_add_materialization_to_datasets_table
alter table "datasets" add column "materialization" json null;

-- migration: 2026_08_18_130000_create_notification_channels_table
create table "notification_channels" ("id" bigserial not null primary key, "ulid" char(26) not null, "organization_id" bigint not null, "type" varchar(16) not null, "name" varchar(255) not null, "config" text null, "enabled" boolean not null default '1', "last_delivery_at" timestamp(0) without time zone null, "last_error" text null, "last_error_at" timestamp(0) without time zone null, "created_by" bigint null, "created_at" timestamp(0) without time zone null, "updated_at" timestamp(0) without time zone null, "deleted_at" timestamp(0) without time zone null);
alter table "notification_channels" add constraint "notification_channels_organization_id_foreign" foreign key ("organization_id") references "organizations" ("id") on delete cascade;
alter table "notification_channels" add constraint "notification_channels_created_by_foreign" foreign key ("created_by") references "users" ("id") on delete set null;
create index "notification_channels_organization_id_enabled_index" on "notification_channels" ("organization_id", "enabled");
create index "notification_channels_organization_id_type_index" on "notification_channels" ("organization_id", "type");
alter table "notification_channels" add constraint "notification_channels_ulid_unique" unique ("ulid");

-- migration: 2026_08_18_130001_add_channel_targets_to_notifications
create table "dashboard_subscription_channels" ("id" bigserial not null primary key, "dashboard_subscription_id" bigint not null, "notification_channel_id" bigint not null);
alter table "dashboard_subscription_channels" add constraint "dashboard_subscription_channels_dashboard_subscription_id_foreign" foreign key ("dashboard_subscription_id") references "dashboard_subscriptions" ("id") on delete cascade;
alter table "dashboard_subscription_channels" add constraint "dashboard_subscription_channels_notification_channel_id_foreign" foreign key ("notification_channel_id") references "notification_channels" ("id") on delete cascade;
alter table "dashboard_subscription_channels" add constraint "dashboard_subscription_channels_unique" unique ("dashboard_subscription_id", "notification_channel_id");
create index "dashboard_subscription_channels_channel_idx" on "dashboard_subscription_channels" ("notification_channel_id");
create table "widget_alert_channels" ("id" bigserial not null primary key, "widget_alert_id" bigint not null, "notification_channel_id" bigint not null);
alter table "widget_alert_channels" add constraint "widget_alert_channels_widget_alert_id_foreign" foreign key ("widget_alert_id") references "widget_alerts" ("id") on delete cascade;
alter table "widget_alert_channels" add constraint "widget_alert_channels_notification_channel_id_foreign" foreign key ("notification_channel_id") references "notification_channels" ("id") on delete cascade;
alter table "widget_alert_channels" add constraint "widget_alert_channels_unique" unique ("widget_alert_id", "notification_channel_id");
create index "widget_alert_channels_channel_idx" on "widget_alert_channels" ("notification_channel_id");
alter table "dashboard_subscriptions" add column "attachments" json null;

-- migration: 2026_08_18_140000_add_query_run_indexes
create index "query_runs_org_exec_ms_index" on "query_runs" ("organization_id", "exec_ms");
create index "query_runs_org_source_created_index" on "query_runs" ("organization_id", "data_source_id", "created_at");
create index "query_runs_org_user_created_index" on "query_runs" ("organization_id", "user_id", "created_at");
create index "query_runs_created_at_index" on "query_runs" ("created_at");

-- migration: 2026_08_18_140001_add_trash_columns_to_soft_deleting_tables
alter table "dashboards" add column "deleted_by" bigint null;
create index "dashboards_org_deleted_at_index" on "dashboards" ("organization_id", "deleted_at");
alter table "widgets" add column "deleted_by" bigint null;
create index "widgets_org_deleted_at_index" on "widgets" ("organization_id", "deleted_at");
alter table "datasets" add column "deleted_by" bigint null;
create index "datasets_org_deleted_at_index" on "datasets" ("organization_id", "deleted_at");
alter table "data_sources" add column "deleted_by" bigint null;
create index "data_sources_org_deleted_at_index" on "data_sources" ("organization_id", "deleted_at");
alter table "collections" add column "deleted_by" bigint null;
create index "collections_org_deleted_at_index" on "collections" ("organization_id", "deleted_at");
alter table "sql_snippets" add column "deleted_by" bigint null;
create index "sql_snippets_org_deleted_at_index" on "sql_snippets" ("organization_id", "deleted_at");
alter table "widget_alerts" add column "deleted_by" bigint null;
create index "widget_alerts_org_deleted_at_index" on "widget_alerts" ("organization_id", "deleted_at");
alter table "dashboard_subscriptions" add column "deleted_by" bigint null;
create index "dashboard_subscriptions_org_deleted_at_index" on "dashboard_subscriptions" ("organization_id", "deleted_at");

-- migration: 2026_08_18_150001_create_browse_tables
create table "browse_tables" ("id" bigserial not null primary key, "organization_id" bigint not null, "data_source_id" bigint not null, "schema_name" varchar(191) null, "table_name" varchar(191) not null, "table_type" varchar(16) not null default 'table', "row_estimate" bigint null, "columns_count" integer not null default '0', "columns_json" json null, "search_text" text not null, "synced_at" timestamp(0) without time zone null, "created_at" timestamp(0) without time zone null, "updated_at" timestamp(0) without time zone null);
alter table "browse_tables" add constraint "browse_tables_organization_id_foreign" foreign key ("organization_id") references "organizations" ("id") on delete cascade;
alter table "browse_tables" add constraint "browse_tables_data_source_id_foreign" foreign key ("data_source_id") references "data_sources" ("id") on delete cascade;
alter table "browse_tables" add constraint "browse_tables_source_name" unique ("data_source_id", "table_name");
create index "browse_tables_org_name" on "browse_tables" ("organization_id", "table_name");
create table "xray_runs" ("id" bigserial not null primary key, "organization_id" bigint not null, "dashboard_id" bigint not null, "dataset_id" bigint null, "dataset_generated" boolean not null default '0', "widget_ulids" json not null, "source_table" varchar(191) null, "created_by" bigint null, "created_at" timestamp(0) without time zone null, "updated_at" timestamp(0) without time zone null);
alter table "xray_runs" add constraint "xray_runs_organization_id_foreign" foreign key ("organization_id") references "organizations" ("id") on delete cascade;
alter table "xray_runs" add constraint "xray_runs_dashboard_id_foreign" foreign key ("dashboard_id") references "dashboards" ("id") on delete cascade;
alter table "xray_runs" add constraint "xray_runs_dataset_id_foreign" foreign key ("dataset_id") references "datasets" ("id") on delete set null;
alter table "xray_runs" add constraint "xray_runs_created_by_foreign" foreign key ("created_by") references "users" ("id") on delete set null;
alter table "xray_runs" add constraint "xray_runs_dashboard_id_unique" unique ("dashboard_id");

-- migration: 2026_08_18_180001_add_warehouse_credentials_to_data_sources_table
alter table "data_sources" add column "credentials" text null;

-- migration: 2026_08_18_200001_add_trash_columns_to_notification_channels
alter table "notification_channels" add column "deleted_by" bigint null;
create index "notification_channels_org_deleted_at_index" on "notification_channels" ("organization_id", "deleted_at");

-- migration: 2026_08_19_100001_create_table_metadata_tables
create table "table_metadata" ("id" bigserial not null primary key, "organization_id" bigint not null, "data_source_id" bigint not null, "table_name" varchar(191) not null, "display_name" varchar(191) null, "description" varchar(1000) null, "is_hidden" boolean not null default '0', "label_column" varchar(191) null, "orphaned_at" timestamp(0) without time zone null, "created_at" timestamp(0) without time zone null, "updated_at" timestamp(0) without time zone null);
alter table "table_metadata" add constraint "table_metadata_organization_id_foreign" foreign key ("organization_id") references "organizations" ("id") on delete cascade;
alter table "table_metadata" add constraint "table_metadata_data_source_id_foreign" foreign key ("data_source_id") references "data_sources" ("id") on delete cascade;
alter table "table_metadata" add constraint "table_metadata_source_name" unique ("data_source_id", "table_name");
create index "table_metadata_org_source" on "table_metadata" ("organization_id", "data_source_id");
create table "column_metadata" ("id" bigserial not null primary key, "organization_id" bigint not null, "data_source_id" bigint not null, "table_name" varchar(191) not null, "column_name" varchar(191) not null, "display_name" varchar(191) null, "description" varchar(1000) null, "is_hidden" boolean not null default '0', "semantic_type" varchar(32) null, "format_options" json null, "fk_table" varchar(191) null, "fk_key_column" varchar(191) null, "fk_label_column" varchar(191) null, "orphaned_at" timestamp(0) without time zone null, "created_at" timestamp(0) without time zone null, "updated_at" timestamp(0) without time zone null);
alter table "column_metadata" add constraint "column_metadata_organization_id_foreign" foreign key ("organization_id") references "organizations" ("id") on delete cascade;
alter table "column_metadata" add constraint "column_metadata_data_source_id_foreign" foreign key ("data_source_id") references "data_sources" ("id") on delete cascade;
alter table "column_metadata" add constraint "column_metadata_source_table_column" unique ("data_source_id", "table_name", "column_name");
create index "column_metadata_org_source" on "column_metadata" ("organization_id", "data_source_id");

-- migration: 2026_08_19_110001_create_timeline_tables
create table "timelines" ("id" bigserial not null primary key, "ulid" char(26) not null, "organization_id" bigint not null, "name" varchar(255) not null, "description" varchar(500) null, "icon" varchar(32) not null default 'flag', "color" varchar(32) not null default 'var(--c-1)', "archived" boolean not null default '0', "dataset_id" bigint null, "dashboard_id" bigint null, "created_by" bigint null, "created_at" timestamp(0) without time zone null, "updated_at" timestamp(0) without time zone null, "deleted_at" timestamp(0) without time zone null, "deleted_by" bigint null);
alter table "timelines" add constraint "timelines_organization_id_foreign" foreign key ("organization_id") references "organizations" ("id") on delete cascade;
alter table "timelines" add constraint "timelines_dataset_id_foreign" foreign key ("dataset_id") references "datasets" ("id") on delete cascade;
alter table "timelines" add constraint "timelines_dashboard_id_foreign" foreign key ("dashboard_id") references "dashboards" ("id") on delete cascade;
alter table "timelines" add constraint "timelines_created_by_foreign" foreign key ("created_by") references "users" ("id") on delete set null;
create index "timelines_organization_id_archived_deleted_at_index" on "timelines" ("organization_id", "archived", "deleted_at");
create index "timelines_organization_id_deleted_at_index" on "timelines" ("organization_id", "deleted_at");
create index "timelines_dashboard_id_index" on "timelines" ("dashboard_id");
create index "timelines_dataset_id_index" on "timelines" ("dataset_id");
alter table "timelines" add constraint "timelines_ulid_unique" unique ("ulid");
create table "timeline_events" ("id" bigserial not null primary key, "ulid" char(26) not null, "organization_id" bigint not null, "timeline_id" bigint not null, "title" varchar(255) not null, "description" varchar(1000) null, "icon" varchar(32) null, "color" varchar(32) null, "occurred_at" timestamp(0) without time zone not null, "all_day" boolean not null default '1', "created_by" bigint null, "created_at" timestamp(0) without time zone null, "updated_at" timestamp(0) without time zone null, "deleted_at" timestamp(0) without time zone null, "deleted_by" bigint null);
alter table "timeline_events" add constraint "timeline_events_organization_id_foreign" foreign key ("organization_id") references "organizations" ("id") on delete cascade;
alter table "timeline_events" add constraint "timeline_events_timeline_id_foreign" foreign key ("timeline_id") references "timelines" ("id") on delete cascade;
alter table "timeline_events" add constraint "timeline_events_created_by_foreign" foreign key ("created_by") references "users" ("id") on delete set null;
create index "timeline_events_organization_id_occurred_at_index" on "timeline_events" ("organization_id", "occurred_at");
create index "timeline_events_timeline_id_occurred_at_index" on "timeline_events" ("timeline_id", "occurred_at");
create index "timeline_events_organization_id_deleted_at_index" on "timeline_events" ("organization_id", "deleted_at");
alter table "timeline_events" add constraint "timeline_events_ulid_unique" unique ("ulid");

-- migration: 2026_08_19_110002_add_timeline_columns_to_dashboards_and_organizations
alter table "organizations" add column "timelines_epoch" bigint null;
alter table "dashboards" add column "timelines_json" json null;

-- migration: 2026_08_19_120001_create_favorites_table
create table "favorites" ("id" bigserial not null primary key, "organization_id" bigint not null, "user_id" bigint not null, "subject_type" varchar(16) not null, "subject_id" bigint not null, "created_at" timestamp(0) without time zone null);
alter table "favorites" add constraint "favorites_organization_id_foreign" foreign key ("organization_id") references "organizations" ("id") on delete cascade;
alter table "favorites" add constraint "favorites_user_id_foreign" foreign key ("user_id") references "users" ("id") on delete cascade;
alter table "favorites" add constraint "favorites_subject_unique" unique ("user_id", "subject_type", "subject_id");
create index "favorites_organization_id_user_id_subject_type_index" on "favorites" ("organization_id", "user_id", "subject_type");

-- migration: 2026_08_19_120002_create_pinned_items_table
create table "pinned_items" ("id" bigserial not null primary key, "organization_id" bigint not null, "collection_id" bigint null, "subject_type" varchar(16) not null, "subject_id" bigint not null, "position" integer not null default '0', "pinned_by" bigint null, "created_at" timestamp(0) without time zone null, "updated_at" timestamp(0) without time zone null);
alter table "pinned_items" add constraint "pinned_items_organization_id_foreign" foreign key ("organization_id") references "organizations" ("id") on delete cascade;
alter table "pinned_items" add constraint "pinned_items_collection_id_foreign" foreign key ("collection_id") references "collections" ("id") on delete cascade;
alter table "pinned_items" add constraint "pinned_items_pinned_by_foreign" foreign key ("pinned_by") references "users" ("id") on delete set null;
alter table "pinned_items" add constraint "pins_subject_unique" unique ("organization_id", "subject_type", "subject_id");
create index "pinned_items_organization_id_collection_id_position_index" on "pinned_items" ("organization_id", "collection_id", "position");

-- migration: 2026_08_19_120003_add_verification_to_dashboards_and_datasets
alter table "dashboards" add column "verified_at" timestamp(0) without time zone null;
alter table "dashboards" add column "verified_by" bigint null;
alter table "dashboards" add constraint "dashboards_verified_by_foreign" foreign key ("verified_by") references "users" ("id") on delete set null;
alter table "dashboards" add column "verification_note" varchar(500) null;
alter table "dashboards" add column "verification_revoked_at" timestamp(0) without time zone null;
alter table "dashboards" add column "verification_revoked_reason" varchar(32) null;
create index "dashboards_verified_index" on "dashboards" ("organization_id", "verified_at");
alter table "datasets" add column "verified_at" timestamp(0) without time zone null;
alter table "datasets" add column "verified_by" bigint null;
alter table "datasets" add constraint "datasets_verified_by_foreign" foreign key ("verified_by") references "users" ("id") on delete set null;
alter table "datasets" add column "verification_note" varchar(500) null;
alter table "datasets" add column "verification_revoked_at" timestamp(0) without time zone null;
alter table "datasets" add column "verification_revoked_reason" varchar(32) null;
create index "datasets_verified_index" on "datasets" ("organization_id", "verified_at");

-- migration: 2026_08_19_120004_create_verification_events_table
create table "verification_events" ("id" bigserial not null primary key, "organization_id" bigint not null, "subject_type" varchar(16) not null, "subject_id" bigint not null, "action" varchar(16) not null, "reason" varchar(32) null, "note" varchar(500) null, "actor_id" bigint null, "occurred_at" timestamp(0) without time zone not null);
alter table "verification_events" add constraint "verification_events_organization_id_foreign" foreign key ("organization_id") references "organizations" ("id") on delete cascade;
alter table "verification_events" add constraint "verification_events_actor_id_foreign" foreign key ("actor_id") references "users" ("id") on delete set null;
create index "verification_events_subject_index" on "verification_events" ("organization_id", "subject_type", "subject_id", "occurred_at");

-- migration: 2026_08_19_130000_create_onboarding_states_table
create table "onboarding_states" ("id" bigserial not null primary key, "ulid" char(26) not null, "organization_id" bigint not null, "user_id" bigint not null, "steps" json null, "started_at" timestamp(0) without time zone null, "skipped_at" timestamp(0) without time zone null, "completed_at" timestamp(0) without time zone null, "sample_data_at" timestamp(0) without time zone null, "created_at" timestamp(0) without time zone null, "updated_at" timestamp(0) without time zone null);
alter table "onboarding_states" add constraint "onboarding_states_organization_id_foreign" foreign key ("organization_id") references "organizations" ("id") on delete cascade;
alter table "onboarding_states" add constraint "onboarding_states_user_id_foreign" foreign key ("user_id") references "users" ("id") on delete cascade;
alter table "onboarding_states" add constraint "onboarding_states_organization_id_user_id_unique" unique ("organization_id", "user_id");
alter table "onboarding_states" add constraint "onboarding_states_ulid_unique" unique ("ulid");

-- migration: 2026_08_19_150001_create_dataset_rollups_table
create table "dataset_rollups" ("id" bigserial not null primary key, "ulid" varchar(26) not null, "organization_id" bigint not null, "dataset_id" bigint not null, "created_by" bigint null, "name" varchar(255) not null, "definition" json not null, "schedule" json null, "status" varchar(16) not null default 'idle', "last_run_at" timestamp(0) without time zone null, "last_row_count" bigint null, "error" varchar(500) null, "token" varchar(32) null, "columns" json null, "timezone" varchar(64) null, "definition_hash" varchar(64) null, "created_at" timestamp(0) without time zone null, "updated_at" timestamp(0) without time zone null);
alter table "dataset_rollups" add constraint "dataset_rollups_organization_id_foreign" foreign key ("organization_id") references "organizations" ("id") on delete cascade;
alter table "dataset_rollups" add constraint "dataset_rollups_dataset_id_foreign" foreign key ("dataset_id") references "datasets" ("id") on delete cascade;
alter table "dataset_rollups" add constraint "dataset_rollups_created_by_foreign" foreign key ("created_by") references "users" ("id") on delete set null;
create index "dataset_rollups_organization_id_dataset_id_index" on "dataset_rollups" ("organization_id", "dataset_id");
create index "dataset_rollups_last_run_at_index" on "dataset_rollups" ("last_run_at");
alter table "dataset_rollups" add constraint "dataset_rollups_dataset_id_name_unique" unique ("dataset_id", "name");
alter table "dataset_rollups" add constraint "dataset_rollups_ulid_unique" unique ("ulid");

-- migration: 2026_08_19_160001_create_sso_connections_table
create table "sso_connections" ("id" bigserial not null primary key, "organization_id" bigint not null, "ulid" char(26) not null, "enabled" boolean not null default '0', "idp_entity_id" varchar(255) null, "idp_sso_url" text null, "idp_slo_url" text null, "idp_certificates" json null, "nameid_format" varchar(160) not null default 'urn:oasis:names:tc:SAML:1.1:nameid-format:emailAddress', "sp_certificate" text null, "sp_private_key" text null, "request_binding" varchar(16) not null default 'redirect', "want_assertions_signed" boolean not null default '1', "want_response_signed" boolean not null default '0', "sign_authn_requests" boolean not null default '0', "allow_idp_initiated" boolean not null default '0', "clock_skew_s" smallint not null default '60', "jit_provisioning" boolean not null default '1', "attribute_map" json null, "group_role_map" json null, "default_role" varchar(16) not null default 'viewer', "last_login_at" timestamp(0) without time zone null, "created_at" timestamp(0) without time zone null, "updated_at" timestamp(0) without time zone null);
alter table "sso_connections" add constraint "sso_connections_organization_id_foreign" foreign key ("organization_id") references "organizations" ("id") on delete cascade;
alter table "sso_connections" add constraint "sso_connections_organization_id_unique" unique ("organization_id");
alter table "sso_connections" add constraint "sso_connections_ulid_unique" unique ("ulid");

-- migration: 2026_08_19_160002_create_scim_tables
create table "scim_tokens" ("id" bigserial not null primary key, "organization_id" bigint not null, "created_by" bigint null, "name" varchar(255) not null, "token_prefix" varchar(24) not null, "token_hash" char(64) not null, "last_used_at" timestamp(0) without time zone null, "revoked_at" timestamp(0) without time zone null, "expires_at" timestamp(0) without time zone null, "created_at" timestamp(0) without time zone null, "updated_at" timestamp(0) without time zone null);
alter table "scim_tokens" add constraint "scim_tokens_organization_id_foreign" foreign key ("organization_id") references "organizations" ("id") on delete cascade;
alter table "scim_tokens" add constraint "scim_tokens_created_by_foreign" foreign key ("created_by") references "users" ("id") on delete set null;
create index "scim_tokens_organization_id_revoked_at_index" on "scim_tokens" ("organization_id", "revoked_at");
create index "scim_tokens_token_prefix_index" on "scim_tokens" ("token_prefix");
alter table "scim_tokens" add constraint "scim_tokens_token_hash_unique" unique ("token_hash");
create index "scim_tokens_expires_at_index" on "scim_tokens" ("expires_at");
create table "scim_groups" ("id" bigserial not null primary key, "organization_id" bigint not null, "ulid" char(26) not null, "display_name" varchar(255) not null, "external_id" varchar(255) null, "created_at" timestamp(0) without time zone null, "updated_at" timestamp(0) without time zone null);
alter table "scim_groups" add constraint "scim_groups_organization_id_foreign" foreign key ("organization_id") references "organizations" ("id") on delete cascade;
alter table "scim_groups" add constraint "scim_groups_organization_id_display_name_unique" unique ("organization_id", "display_name");
create index "scim_groups_organization_id_external_id_index" on "scim_groups" ("organization_id", "external_id");
alter table "scim_groups" add constraint "scim_groups_ulid_unique" unique ("ulid");
create table "scim_group_user" ("id" bigserial not null primary key, "scim_group_id" bigint not null, "user_id" bigint not null, "created_at" timestamp(0) without time zone null, "updated_at" timestamp(0) without time zone null);
alter table "scim_group_user" add constraint "scim_group_user_scim_group_id_foreign" foreign key ("scim_group_id") references "scim_groups" ("id") on delete cascade;
alter table "scim_group_user" add constraint "scim_group_user_user_id_foreign" foreign key ("user_id") references "users" ("id") on delete cascade;
alter table "scim_group_user" add constraint "scim_group_user_scim_group_id_user_id_unique" unique ("scim_group_id", "user_id");
create index "scim_group_user_user_id_index" on "scim_group_user" ("user_id");

-- migration: 2026_08_19_160003_add_provisioning_columns_to_memberships
alter table "organization_user" add column "provision_source" varchar(16) not null default 'local';
alter table "organization_user" add column "external_id" varchar(255) null;
alter table "organization_user" add column "deactivated_at" timestamp(0) without time zone null;
create index "organization_user_org_live_idx" on "organization_user" ("organization_id", "deactivated_at");
create index "organization_user_org_ext_idx" on "organization_user" ("organization_id", "external_id");
alter table "users" add column "deactivated_at" timestamp(0) without time zone null;
create index "users_deactivated_at_index" on "users" ("deactivated_at");

-- migration: 2026_08_19_170001_add_assistant_flags_to_embed_channels
alter table "embed_tokens" add column "ai_enabled" boolean not null default '0';
alter table "public_links" add column "ai_enabled" boolean not null default '0';

-- migration: 2026_08_19_170002_create_organization_llm_keys_table
create table "organization_llm_keys" ("id" bigserial not null primary key, "organization_id" bigint not null, "provider" varchar(32) not null, "encrypted_key" text null, "key_suffix" varchar(8) not null default '', "default_model" varchar(120) null, "updated_by" bigint null, "created_at" timestamp(0) without time zone null, "updated_at" timestamp(0) without time zone null);
alter table "organization_llm_keys" add constraint "organization_llm_keys_organization_id_foreign" foreign key ("organization_id") references "organizations" ("id") on delete cascade;
alter table "organization_llm_keys" add constraint "organization_llm_keys_updated_by_foreign" foreign key ("updated_by") references "users" ("id") on delete set null;
alter table "organization_llm_keys" add constraint "organization_llm_keys_organization_id_provider_unique" unique ("organization_id", "provider");

-- migration: 2026_08_19_170003_create_ai_usage_counters_table
create table "ai_usage_counters" ("id" bigserial not null primary key, "organization_id" bigint not null, "period" varchar(7) not null, "surface" varchar(32) not null, "questions" integer not null default '0', "input_tokens" bigint not null default '0', "output_tokens" bigint not null default '0', "created_at" timestamp(0) without time zone null, "updated_at" timestamp(0) without time zone null);
alter table "ai_usage_counters" add constraint "ai_usage_counters_organization_id_foreign" foreign key ("organization_id") references "organizations" ("id") on delete cascade;
alter table "ai_usage_counters" add constraint "ai_usage_counters_organization_id_period_surface_unique" unique ("organization_id", "period", "surface");

-- migration: 2026_08_19_170004_add_insight_mode_to_dashboard_subscriptions
alter table "dashboard_subscriptions" add column "mode" varchar(16) not null default 'digest';
alter table "dashboard_subscriptions" add column "insight_json" json null;

-- migration: 2026_08_20_100001_rename_hidden_to_is_hidden_on_metadata_tables

-- migration: 2026_09_08_210000_create_solution_installations_table
create table "solution_installations" ("id" bigserial not null primary key, "organization_id" bigint not null, "key" varchar(80) not null, "resources" json not null, "created_at" timestamp(0) without time zone null, "updated_at" timestamp(0) without time zone null);
alter table "solution_installations" add constraint "solution_installations_organization_id_foreign" foreign key ("organization_id") references "organizations" ("id") on delete cascade;
alter table "solution_installations" add constraint "solution_installations_organization_id_key_unique" unique ("organization_id", "key");

-- migration: 2026_09_09_010000_create_upload_imports_table
create table "upload_imports" ("id" bigserial not null primary key, "ulid" char(26) not null, "organization_id" bigint not null, "data_source_id" bigint null, "created_by" bigint null, "table_name" varchar(40) not null, "file_name" varchar(255) not null, "file_hash" varchar(64) not null, "sheet_name" varchar(255) null, "mode" varchar(16) not null, "row_count" integer not null, "columns" json not null, "created_at" timestamp(0) without time zone null, "updated_at" timestamp(0) without time zone null);
alter table "upload_imports" add constraint "upload_imports_organization_id_foreign" foreign key ("organization_id") references "organizations" ("id") on delete cascade;
alter table "upload_imports" add constraint "upload_imports_data_source_id_foreign" foreign key ("data_source_id") references "data_sources" ("id") on delete set null;
alter table "upload_imports" add constraint "upload_imports_created_by_foreign" foreign key ("created_by") references "users" ("id") on delete set null;
create index "upload_imports_organization_id_table_name_id_index" on "upload_imports" ("organization_id", "table_name", "id");
alter table "upload_imports" add constraint "upload_imports_ulid_unique" unique ("ulid");

-- migration: 2026_09_09_030000_create_access_groups_tables
create table "access_groups" ("id" bigserial not null primary key, "ulid" char(26) not null, "organization_id" bigint not null, "name" varchar(160) not null, "description" varchar(1000) null, "created_at" timestamp(0) without time zone null, "updated_at" timestamp(0) without time zone null);
alter table "access_groups" add constraint "access_groups_organization_id_foreign" foreign key ("organization_id") references "organizations" ("id") on delete cascade;
alter table "access_groups" add constraint "access_groups_organization_id_name_unique" unique ("organization_id", "name");
alter table "access_groups" add constraint "access_groups_organization_id_id_unique" unique ("organization_id", "id");
alter table "access_groups" add constraint "access_groups_ulid_unique" unique ("ulid");
create table "access_group_members" ("organization_id" bigint not null, "access_group_id" bigint not null, "user_id" bigint not null);
alter table "access_group_members" add primary key ("access_group_id", "user_id");
create index "agm_member_idx" on "access_group_members" ("organization_id", "user_id");
alter table "access_group_members" add constraint "agm_group_fk" foreign key ("organization_id", "access_group_id") references "access_groups" ("organization_id", "id") on delete cascade;
alter table "access_group_members" add constraint "agm_member_fk" foreign key ("organization_id", "user_id") references "organization_user" ("organization_id", "user_id") on delete cascade;
create table "group_access_grants" ("id" bigserial not null primary key, "organization_id" bigint not null, "access_group_id" bigint not null, "subject_type" varchar(16) not null, "subject_id" bigint not null, "created_by" bigint null, "created_at" timestamp(0) without time zone null, "updated_at" timestamp(0) without time zone null);
alter table "group_access_grants" add constraint "group_access_grants_created_by_foreign" foreign key ("created_by") references "users" ("id") on delete set null;
alter table "group_access_grants" add constraint "gag_group_fk" foreign key ("organization_id", "access_group_id") references "access_groups" ("organization_id", "id") on delete cascade;
alter table "group_access_grants" add constraint "gag_subject_group_unique" unique ("subject_type", "subject_id", "access_group_id");
create index "gag_subject_idx" on "group_access_grants" ("organization_id", "subject_type", "subject_id");

-- migration: 2026_09_09_050000_add_access_grant_permissions
alter table "access_grants" add column "permission" varchar(16) not null default 'edit';
alter table "group_access_grants" add column "permission" varchar(16) not null default 'edit';

-- migration: 2026_09_09_060000_create_data_source_row_security
alter table "data_sources" add column "row_security_enabled" boolean not null default '0';
alter table "data_sources" add constraint "ds_row_security_org_unique" unique ("organization_id", "id");
create table "data_source_row_rules" ("id" bigserial not null primary key, "organization_id" bigint not null, "data_source_id" bigint not null, "schema_name" varchar(64) not null default '', "table_name" varchar(64) not null, "mode" varchar(16) not null, "column_name" varchar(64) null, "created_at" timestamp(0) without time zone null, "updated_at" timestamp(0) without time zone null);
alter table "data_source_row_rules" add constraint "dsrr_table_unique" unique ("data_source_id", "schema_name", "table_name");
alter table "data_source_row_rules" add constraint "dsrr_org_unique" unique ("organization_id", "id");
alter table "data_source_row_rules" add constraint "dsrr_source_fk" foreign key ("organization_id", "data_source_id") references "data_sources" ("organization_id", "id") on delete cascade;
create table "data_source_row_grants" ("id" bigserial not null primary key, "organization_id" bigint not null, "row_rule_id" bigint not null, "user_id" bigint null, "access_group_id" bigint null, "allowed_values" json not null, "created_at" timestamp(0) without time zone null, "updated_at" timestamp(0) without time zone null);
alter table "data_source_row_grants" add constraint "dsrg_user_unique" unique ("row_rule_id", "user_id");
alter table "data_source_row_grants" add constraint "dsrg_group_unique" unique ("row_rule_id", "access_group_id");
alter table "data_source_row_grants" add constraint "dsrg_rule_fk" foreign key ("organization_id", "row_rule_id") references "data_source_row_rules" ("organization_id", "id") on delete cascade;
alter table "data_source_row_grants" add constraint "dsrg_member_fk" foreign key ("organization_id", "user_id") references "organization_user" ("organization_id", "user_id") on delete cascade;
alter table "data_source_row_grants" add constraint "dsrg_group_fk" foreign key ("organization_id", "access_group_id") references "access_groups" ("organization_id", "id") on delete cascade;

-- migration: 2026_09_09_070000_add_row_security_connection_review
alter table "data_sources" add column "row_security_connection_hash" char(64) null;
alter table "organizations" add column "row_security_enforced" boolean not null default '0';
update "organizations" set "row_security_enforced" = true where "id" in (select "organization_id" from "data_sources" where "row_security_enabled" = true);

-- migration: 2026_09_09_080000_bind_import_history_to_storage
alter table "upload_imports" add column "storage_fingerprint" char(64) null;
create index "upload_imports_storage_table_index" on "upload_imports" ("organization_id", "storage_fingerprint", "table_name", "id");

-- migration: 2026_09_09_090000_bind_notification_execution_principals
alter table "widget_alerts" add column "run_as_user_id" bigint null;
alter table "widget_alerts" add constraint "widget_alerts_run_as_user_id_foreign" foreign key ("run_as_user_id") references "users" ("id") on delete set null;
alter table "widget_alerts" add column "execution_bound" boolean not null default '0';
alter table "dashboard_subscriptions" add column "run_as_user_id" bigint null;
alter table "dashboard_subscriptions" add constraint "dashboard_subscriptions_run_as_user_id_foreign" foreign key ("run_as_user_id") references "users" ("id") on delete set null;
alter table "dashboard_subscriptions" add column "execution_bound" boolean not null default '0';
alter table "widget_alerts" add column "last_value_scope_hash" char(64) null;

-- migration: 2026_09_09_100000_bind_query_run_connection_settings
alter table "query_runs" add column "source_fingerprint" varchar(64) null;

-- migration: 2026_09_09_110000_expand_alert_aggregation
alter table "widget_alerts" alter column "aggregation" type varchar(20), alter column "aggregation" set not null, alter column "aggregation" set default 'first', alter column "aggregation" drop identity if exists;
comment on column "widget_alerts"."aggregation" is NULL;

-- migration: 2026_09_09_120000_add_alert_evaluation_status
alter table "widget_alerts" add column "last_evaluation" json null;

-- migration: 2026_09_09_130000_add_subscription_delivery_status
alter table "dashboard_subscriptions" add column "last_delivery" json null;

-- migration: 2026_09_09_140000_create_demo_sessions
alter table "users" add column "demo_expires_at" timestamp(0) without time zone null;
create table "demo_sessions" ("id" bigserial not null primary key, "organization_id" bigint not null, "user_id" bigint not null, "database_path" varchar(255) not null, "dashboard_ulid" char(26) not null, "expires_at" timestamp(0) without time zone not null, "created_at" timestamp(0) without time zone null, "updated_at" timestamp(0) without time zone null);
alter table "demo_sessions" add constraint "demo_sessions_organization_id_foreign" foreign key ("organization_id") references "organizations" ("id") on delete cascade;
alter table "demo_sessions" add constraint "demo_sessions_user_id_foreign" foreign key ("user_id") references "users" ("id") on delete cascade;
alter table "demo_sessions" add constraint "demo_sessions_organization_id_unique" unique ("organization_id");
alter table "demo_sessions" add constraint "demo_sessions_user_id_unique" unique ("user_id");
create index "demo_sessions_expires_at_index" on "demo_sessions" ("expires_at");

-- migration: 2026_09_09_150000_add_operational_monitoring_to_memberships
alter table "organization_user" add column "operational_monitoring" boolean not null default '0';
alter table "organization_user" add column "monitoring_granted_at" timestamp(0) without time zone null;
alter table "organization_user" add column "monitoring_granted_by" bigint null;
alter table "organization_user" add constraint "organization_user_monitoring_granted_by_foreign" foreign key ("monitoring_granted_by") references "users" ("id") on delete set null;

-- migration: 2026_09_09_180000_add_intent_to_onboarding_states
alter table "onboarding_states" add column "intent" varchar(20) null;
