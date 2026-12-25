-- Written by record-migrations.php. Do not edit.

-- migration: 0001_01_00_000000_create_organizations_table
create table "organizations" ("id" integer primary key autoincrement not null, "ulid" varchar not null, "name" varchar not null, "slug" varchar not null, "plan_code" varchar not null default 'free', "settings" text, "trial_ends_at" datetime, "created_at" datetime, "updated_at" datetime, "deleted_at" datetime);
create unique index "organizations_ulid_unique" on "organizations" ("ulid");
create unique index "organizations_slug_unique" on "organizations" ("slug");

-- migration: 0001_01_01_000000_create_users_table
create table "users" ("id" integer primary key autoincrement not null, "ulid" varchar not null, "name" varchar not null, "email" varchar not null, "email_verified_at" datetime, "password" varchar not null, "current_organization_id" integer, "locale" varchar not null default 'en', "remember_token" varchar, "created_at" datetime, "updated_at" datetime, foreign key("current_organization_id") references "organizations"("id") on delete set null);
create unique index "users_ulid_unique" on "users" ("ulid");
create unique index "users_email_unique" on "users" ("email");
create table "organization_user" ("id" integer primary key autoincrement not null, "organization_id" integer not null, "user_id" integer not null, "role" varchar not null, "invited_at" datetime, "joined_at" datetime, "created_at" datetime, "updated_at" datetime, foreign key("organization_id") references "organizations"("id") on delete cascade, foreign key("user_id") references "users"("id") on delete cascade);
create unique index "organization_user_organization_id_user_id_unique" on "organization_user" ("organization_id", "user_id");
create table "password_reset_tokens" ("email" varchar not null, "token" varchar not null, "created_at" datetime, primary key ("email"));
create table "sessions" ("id" varchar not null, "user_id" integer, "ip_address" varchar, "user_agent" text, "payload" text not null, "last_activity" integer not null, primary key ("id"));
create index "sessions_user_id_index" on "sessions" ("user_id");
create index "sessions_last_activity_index" on "sessions" ("last_activity");

-- migration: 0001_01_01_000001_create_cache_table
create table "cache" ("key" varchar not null, "value" text not null, "expiration" integer not null, primary key ("key"));
create index "cache_expiration_index" on "cache" ("expiration");
create table "cache_locks" ("key" varchar not null, "owner" varchar not null, "expiration" integer not null, primary key ("key"));
create index "cache_locks_expiration_index" on "cache_locks" ("expiration");

-- migration: 0001_01_01_000002_create_jobs_table
create table "jobs" ("id" integer primary key autoincrement not null, "queue" varchar not null, "payload" text not null, "attempts" integer not null, "reserved_at" integer, "available_at" integer not null, "created_at" integer not null);
create index "jobs_queue_index" on "jobs" ("queue");
create table "job_batches" ("id" varchar not null, "name" varchar not null, "total_jobs" integer not null, "pending_jobs" integer not null, "failed_jobs" integer not null, "failed_job_ids" text not null, "options" text, "cancelled_at" integer, "created_at" integer not null, "finished_at" integer, primary key ("id"));
create table "failed_jobs" ("id" integer primary key autoincrement not null, "uuid" varchar not null, "connection" varchar not null, "queue" varchar not null, "payload" text not null, "exception" text not null, "failed_at" datetime not null default CURRENT_TIMESTAMP);
create index "failed_jobs_connection_queue_failed_at_index" on "failed_jobs" ("connection", "queue", "failed_at");
create unique index "failed_jobs_uuid_unique" on "failed_jobs" ("uuid");

-- migration: 2026_08_16_000100_create_data_source_tables
create table "data_sources" ("id" integer primary key autoincrement not null, "ulid" varchar not null, "organization_id" integer not null, "name" varchar not null, "engine" varchar not null, "mode" varchar not null default 'direct', "host" varchar, "port" integer, "database" varchar, "username" varchar, "password" text, "ssh_host" varchar, "ssh_port" integer, "ssh_user" varchar, "ssh_password" text, "ssh_private_key" text, "ssh_use_key" tinyint(1) not null default '0', "read_only" tinyint(1) not null default '1', "options" text, "status" varchar not null default 'unknown', "server_version" varchar, "last_checked_at" datetime, "created_by" integer, "created_at" datetime, "updated_at" datetime, "deleted_at" datetime, foreign key("organization_id") references "organizations"("id") on delete cascade, foreign key("created_by") references "users"("id") on delete set null);
create index "data_sources_organization_id_name_index" on "data_sources" ("organization_id", "name");
create unique index "data_sources_ulid_unique" on "data_sources" ("ulid");
create table "data_source_schemas" ("id" integer primary key autoincrement not null, "data_source_id" integer not null, "schema_json" text not null, "tables_count" integer not null default '0', "introspected_at" datetime, "created_at" datetime, "updated_at" datetime, foreign key("data_source_id") references "data_sources"("id") on delete cascade);
create unique index "data_source_schemas_data_source_id_unique" on "data_source_schemas" ("data_source_id");
create table "query_runs" ("id" integer primary key autoincrement not null, "organization_id" integer not null, "data_source_id" integer not null, "widget_id" integer, "dashboard_id" integer, "dataset_id" integer, "source" varchar not null, "user_id" integer, "embed_jti" varchar, "sql" text not null, "bindings_count" integer not null default '0', "status" varchar not null, "row_count" integer, "exec_ms" integer, "cache_hit" tinyint(1) not null default '0', "error" text, "created_at" datetime);
create index "query_runs_organization_id_created_at_index" on "query_runs" ("organization_id", "created_at");
create index "query_runs_organization_id_index" on "query_runs" ("organization_id");
create index "query_runs_data_source_id_index" on "query_runs" ("data_source_id");

-- migration: 2026_08_16_000200_create_widget_tables
create table "widgets" ("id" integer primary key autoincrement not null, "ulid" varchar not null, "organization_id" integer not null, "dataset_id" integer, "data_source_id" integer not null, "kind" varchar not null, "name" varchar not null, "description" text, "spec" text not null, "spec_hash" varchar not null, "created_by" integer, "created_at" datetime, "updated_at" datetime, "deleted_at" datetime, foreign key("organization_id") references "organizations"("id") on delete cascade, foreign key("data_source_id") references "data_sources"("id") on delete cascade, foreign key("created_by") references "users"("id") on delete set null);
create index "widgets_organization_id_kind_index" on "widgets" ("organization_id", "kind");
create unique index "widgets_ulid_unique" on "widgets" ("ulid");

-- migration: 2026_08_16_000300_create_dashboard_tables
create table "dashboards" ("id" integer primary key autoincrement not null, "ulid" varchar not null, "organization_id" integer not null, "name" varchar not null, "slug" varchar not null, "description" text, "layout_json" text not null default '[]', "filters_json" text not null default '[]', "published_version_id" integer, "published_at" datetime, "draft_updated_at" datetime, "created_by" integer, "created_at" datetime, "updated_at" datetime, "deleted_at" datetime, foreign key("organization_id") references "organizations"("id") on delete cascade, foreign key("created_by") references "users"("id") on delete set null);
create unique index "dashboards_organization_id_slug_unique" on "dashboards" ("organization_id", "slug");
create index "dashboards_organization_id_name_index" on "dashboards" ("organization_id", "name");
create unique index "dashboards_ulid_unique" on "dashboards" ("ulid");

-- migration: 2026_08_16_000400_create_dataset_tables
create table "datasets" ("id" integer primary key autoincrement not null, "ulid" varchar not null, "organization_id" integer not null, "data_source_id" integer not null, "name" varchar not null, "slug" varchar not null, "description" text, "definition" text not null, "definition_hash" varchar not null, "version" integer not null default '1', "status" varchar not null default 'draft', "created_by" integer, "created_at" datetime, "updated_at" datetime, "deleted_at" datetime, foreign key("organization_id") references "organizations"("id") on delete cascade, foreign key("data_source_id") references "data_sources"("id") on delete cascade, foreign key("created_by") references "users"("id") on delete set null);
create index "datasets_organization_id_index" on "datasets" ("organization_id");
create unique index "datasets_organization_id_slug_unique" on "datasets" ("organization_id", "slug");
create unique index "datasets_ulid_unique" on "datasets" ("ulid");
create index "datasets_definition_hash_index" on "datasets" ("definition_hash");
create table "__temp__widgets" ("id" integer primary key autoincrement not null, "ulid" varchar not null, "organization_id" integer not null, "dataset_id" integer, "data_source_id" integer not null, "kind" varchar not null, "name" varchar not null, "description" text, "spec" text not null, "spec_hash" varchar not null, "created_by" integer, "created_at" datetime, "updated_at" datetime, "deleted_at" datetime, foreign key("created_by") references users("id") on delete set null on update no action, foreign key("data_source_id") references data_sources("id") on delete cascade on update no action, foreign key("organization_id") references organizations("id") on delete cascade on update no action, foreign key("dataset_id") references "datasets"("id") on delete set null);
insert into "__temp__widgets" ("id", "ulid", "organization_id", "dataset_id", "data_source_id", "kind", "name", "description", "spec", "spec_hash", "created_by", "created_at", "updated_at", "deleted_at") select "id", "ulid", "organization_id", "dataset_id", "data_source_id", "kind", "name", "description", "spec", "spec_hash", "created_by", "created_at", "updated_at", "deleted_at" from "widgets";
drop table "widgets";
alter table "__temp__widgets" rename to "widgets";
create index "widgets_organization_id_kind_index" on "widgets" ("organization_id", "kind");
create unique index "widgets_ulid_unique" on "widgets" ("ulid");

-- migration: 2026_08_16_000500_create_dashboard_version_tables
create table "dashboard_versions" ("id" integer primary key autoincrement not null, "ulid" varchar not null, "dashboard_id" integer not null, "version" integer not null, "snapshot" text not null, "content_hash" varchar not null, "source" varchar not null default 'publish', "notes" text, "created_by" integer, "created_at" datetime, foreign key("dashboard_id") references "dashboards"("id") on delete cascade, foreign key("created_by") references "users"("id") on delete set null);
create unique index "dashboard_versions_dashboard_id_version_unique" on "dashboard_versions" ("dashboard_id", "version");
create index "dashboard_versions_dashboard_id_content_hash_index" on "dashboard_versions" ("dashboard_id", "content_hash");
create unique index "dashboard_versions_ulid_unique" on "dashboard_versions" ("ulid");
create table "dashboard_shares" ("id" integer primary key autoincrement not null, "ulid" varchar not null, "dashboard_id" integer not null, "mode" varchar not null, "token_hash" varchar, "allowed_origins" text, "allow_params" text, "expires_at" datetime, "created_by" integer, "created_at" datetime, "updated_at" datetime, foreign key("dashboard_id") references "dashboards"("id") on delete cascade, foreign key("created_by") references "users"("id") on delete set null);
create index "dashboard_shares_dashboard_id_mode_index" on "dashboard_shares" ("dashboard_id", "mode");
create unique index "dashboard_shares_ulid_unique" on "dashboard_shares" ("ulid");
create unique index "dashboard_shares_token_hash_unique" on "dashboard_shares" ("token_hash");
create table "embed_tokens" ("id" integer primary key autoincrement not null, "jti" varchar not null, "organization_id" integer not null, "dashboard_id" integer not null, "dashboard_version_id" integer, "subject" varchar, "params_json" text, "allow_json" text, "issued_by" integer, "expires_at" datetime not null, "revoked_at" datetime, "last_used_at" datetime, "created_at" datetime, foreign key("organization_id") references "organizations"("id") on delete cascade, foreign key("dashboard_id") references "dashboards"("id") on delete cascade, foreign key("dashboard_version_id") references "dashboard_versions"("id") on delete set null, foreign key("issued_by") references "users"("id") on delete set null);
create unique index "embed_tokens_jti_unique" on "embed_tokens" ("jti");
create index "embed_tokens_expires_at_index" on "embed_tokens" ("expires_at");
create table "__temp__dashboards" ("id" integer primary key autoincrement not null, "ulid" varchar not null, "organization_id" integer not null, "name" varchar not null, "slug" varchar not null, "description" text, "layout_json" text not null default ('[]'), "filters_json" text not null default ('[]'), "published_version_id" integer, "published_at" datetime, "draft_updated_at" datetime, "created_by" integer, "created_at" datetime, "updated_at" datetime, "deleted_at" datetime, foreign key("created_by") references users("id") on delete set null on update no action, foreign key("organization_id") references organizations("id") on delete cascade on update no action, foreign key("published_version_id") references "dashboard_versions"("id") on delete set null);
insert into "__temp__dashboards" ("id", "ulid", "organization_id", "name", "slug", "description", "layout_json", "filters_json", "published_version_id", "published_at", "draft_updated_at", "created_by", "created_at", "updated_at", "deleted_at") select "id", "ulid", "organization_id", "name", "slug", "description", "layout_json", "filters_json", "published_version_id", "published_at", "draft_updated_at", "created_by", "created_at", "updated_at", "deleted_at" from "dashboards";
drop table "dashboards";
alter table "__temp__dashboards" rename to "dashboards";
create index "dashboards_organization_id_name_index" on "dashboards" ("organization_id", "name");
create unique index "dashboards_organization_id_slug_unique" on "dashboards" ("organization_id", "slug");
create unique index "dashboards_ulid_unique" on "dashboards" ("ulid");

-- migration: 2026_08_16_000600_create_user_llm_keys_table
create table "user_llm_keys" ("id" integer primary key autoincrement not null, "user_id" integer not null, "provider" varchar not null, "encrypted_key" text, "key_suffix" varchar not null default '', "default_model" varchar, "created_at" datetime, "updated_at" datetime, foreign key("user_id") references "users"("id") on delete cascade);
create index "user_llm_keys_user_id_index" on "user_llm_keys" ("user_id");
create unique index "user_llm_keys_user_id_provider_unique" on "user_llm_keys" ("user_id", "provider");

-- migration: 2026_08_16_000700_add_refresh_interval_to_dashboards_table
alter table "dashboards" add column "refresh_interval_s" integer;

-- migration: 2026_08_16_122629_create_personal_access_tokens_table
create table "personal_access_tokens" ("id" integer primary key autoincrement not null, "tokenable_type" varchar not null, "tokenable_id" integer not null, "name" text not null, "token" varchar not null, "abilities" text, "last_used_at" datetime, "expires_at" datetime, "created_at" datetime, "updated_at" datetime);
create index "personal_access_tokens_tokenable_type_tokenable_id_index" on "personal_access_tokens" ("tokenable_type", "tokenable_id");
create unique index "personal_access_tokens_token_unique" on "personal_access_tokens" ("token");
create index "personal_access_tokens_expires_at_index" on "personal_access_tokens" ("expires_at");

-- migration: 2026_08_16_203034_create_agent_conversations_table
create table "agent_conversations" ("id" varchar not null, "participant_type" varchar, "participant_id" integer, "title" varchar not null, "created_at" datetime, "updated_at" datetime, primary key ("id"));
create index "participant_updated_at_index" on "agent_conversations" ("participant_type", "participant_id", "updated_at");
create table "agent_conversation_messages" ("id" varchar not null, "conversation_id" varchar not null, "participant_type" varchar, "participant_id" integer, "agent" varchar not null, "role" varchar not null, "content" text not null, "attachments" text not null, "tool_calls" text not null, "tool_results" text not null, "usage" text not null, "meta" text not null, "approval_state" text, "created_at" datetime, "updated_at" datetime, primary key ("id"));
create index "conversation_index" on "agent_conversation_messages" ("conversation_id", "participant_type", "participant_id", "updated_at");
create index "participant_index" on "agent_conversation_messages" ("participant_type", "participant_id");
create index "agent_conversation_messages_conversation_id_index" on "agent_conversation_messages" ("conversation_id");

-- migration: 2026_08_16_210000_add_organization_id_to_agent_conversations_table
alter table "agent_conversations" add column "organization_id" integer;
create table "__temp__agent_conversations" ("id" varchar not null, "participant_type" varchar, "participant_id" integer, "title" varchar not null, "created_at" datetime, "updated_at" datetime, "organization_id" integer, foreign key("organization_id") references "organizations"("id") on delete set null, primary key ("id"));
insert into "__temp__agent_conversations" ("id", "participant_type", "participant_id", "title", "created_at", "updated_at", "organization_id") select "id", "participant_type", "participant_id", "title", "created_at", "updated_at", "organization_id" from "agent_conversations";
drop table "agent_conversations";
alter table "__temp__agent_conversations" rename to "agent_conversations";
create index "participant_updated_at_index" on "agent_conversations" ("participant_type", "participant_id", "updated_at");

-- migration: 2026_08_16_220000_create_notification_tables
create table "dashboard_subscriptions" ("id" integer primary key autoincrement not null, "ulid" varchar not null, "organization_id" integer not null, "dashboard_id" integer not null, "recipients" text not null, "schedule_kind" varchar not null, "hour" integer not null, "weekday" integer, "monthday" integer, "timezone" varchar not null default 'UTC', "enabled" tinyint(1) not null default '1', "last_sent_at" datetime, "created_by" integer, "created_at" datetime, "updated_at" datetime, "deleted_at" datetime, foreign key("organization_id") references "organizations"("id") on delete cascade, foreign key("dashboard_id") references "dashboards"("id") on delete cascade, foreign key("created_by") references "users"("id") on delete set null);
create index "dashboard_subscriptions_enabled_schedule_kind_index" on "dashboard_subscriptions" ("enabled", "schedule_kind");
create index "dashboard_subscriptions_organization_id_dashboard_id_index" on "dashboard_subscriptions" ("organization_id", "dashboard_id");
create unique index "dashboard_subscriptions_ulid_unique" on "dashboard_subscriptions" ("ulid");
create table "widget_alerts" ("id" integer primary key autoincrement not null, "ulid" varchar not null, "organization_id" integer not null, "widget_id" integer not null, "metric_path" varchar not null, "operator" varchar not null, "threshold" numeric not null, "aggregation" varchar not null default 'first', "recipients" text not null, "cooldown_minutes" integer not null default '60', "enabled" tinyint(1) not null default '1', "last_triggered_at" datetime, "last_value" numeric, "created_by" integer, "created_at" datetime, "updated_at" datetime, "deleted_at" datetime, foreign key("organization_id") references "organizations"("id") on delete cascade, foreign key("widget_id") references "widgets"("id") on delete cascade, foreign key("created_by") references "users"("id") on delete set null);
create index "widget_alerts_enabled_index" on "widget_alerts" ("enabled");
create index "widget_alerts_organization_id_widget_id_index" on "widget_alerts" ("organization_id", "widget_id");
create unique index "widget_alerts_ulid_unique" on "widget_alerts" ("ulid");

-- migration: 2026_08_16_231500_create_collections_table
create table "collections" ("id" integer primary key autoincrement not null, "ulid" varchar not null, "organization_id" integer not null, "name" varchar not null, "slug" varchar not null, "description" text, "color" varchar, "created_by" integer, "created_at" datetime, "updated_at" datetime, "deleted_at" datetime, foreign key("organization_id") references "organizations"("id") on delete cascade, foreign key("created_by") references "users"("id") on delete set null);
create unique index "collections_organization_id_slug_unique" on "collections" ("organization_id", "slug");
create index "collections_organization_id_name_index" on "collections" ("organization_id", "name");
create unique index "collections_ulid_unique" on "collections" ("ulid");
alter table "dashboards" add column "collection_id" integer;
create table "__temp__dashboards" ("id" integer primary key autoincrement not null, "ulid" varchar not null, "organization_id" integer not null, "name" varchar not null, "slug" varchar not null, "description" text, "layout_json" text not null default ('[]'), "filters_json" text not null default ('[]'), "published_version_id" integer, "published_at" datetime, "draft_updated_at" datetime, "created_by" integer, "created_at" datetime, "updated_at" datetime, "deleted_at" datetime, "refresh_interval_s" integer, "collection_id" integer, foreign key("published_version_id") references dashboard_versions("id") on delete set null on update no action, foreign key("organization_id") references organizations("id") on delete cascade on update no action, foreign key("created_by") references users("id") on delete set null on update no action, foreign key("collection_id") references "collections"("id") on delete set null);
insert into "__temp__dashboards" ("id", "ulid", "organization_id", "name", "slug", "description", "layout_json", "filters_json", "published_version_id", "published_at", "draft_updated_at", "created_by", "created_at", "updated_at", "deleted_at", "refresh_interval_s", "collection_id") select "id", "ulid", "organization_id", "name", "slug", "description", "layout_json", "filters_json", "published_version_id", "published_at", "draft_updated_at", "created_by", "created_at", "updated_at", "deleted_at", "refresh_interval_s", "collection_id" from "dashboards";
drop table "dashboards";
alter table "__temp__dashboards" rename to "dashboards";
create index "dashboards_organization_id_name_index" on "dashboards" ("organization_id", "name");
create unique index "dashboards_organization_id_slug_unique" on "dashboards" ("organization_id", "slug");
create unique index "dashboards_ulid_unique" on "dashboards" ("ulid");
alter table "widgets" add column "collection_id" integer;
create table "__temp__widgets" ("id" integer primary key autoincrement not null, "ulid" varchar not null, "organization_id" integer not null, "dataset_id" integer, "data_source_id" integer not null, "kind" varchar not null, "name" varchar not null, "description" text, "spec" text not null, "spec_hash" varchar not null, "created_by" integer, "created_at" datetime, "updated_at" datetime, "deleted_at" datetime, "collection_id" integer, foreign key("dataset_id") references datasets("id") on delete set null on update no action, foreign key("organization_id") references organizations("id") on delete cascade on update no action, foreign key("data_source_id") references data_sources("id") on delete cascade on update no action, foreign key("created_by") references users("id") on delete set null on update no action, foreign key("collection_id") references "collections"("id") on delete set null);
insert into "__temp__widgets" ("id", "ulid", "organization_id", "dataset_id", "data_source_id", "kind", "name", "description", "spec", "spec_hash", "created_by", "created_at", "updated_at", "deleted_at", "collection_id") select "id", "ulid", "organization_id", "dataset_id", "data_source_id", "kind", "name", "description", "spec", "spec_hash", "created_by", "created_at", "updated_at", "deleted_at", "collection_id" from "widgets";
drop table "widgets";
alter table "__temp__widgets" rename to "widgets";
create index "widgets_organization_id_kind_index" on "widgets" ("organization_id", "kind");
create unique index "widgets_ulid_unique" on "widgets" ("ulid");
alter table "datasets" add column "collection_id" integer;
create table "__temp__datasets" ("id" integer primary key autoincrement not null, "ulid" varchar not null, "organization_id" integer not null, "data_source_id" integer not null, "name" varchar not null, "slug" varchar not null, "description" text, "definition" text not null, "definition_hash" varchar not null, "version" integer not null default ('1'), "status" varchar not null default ('draft'), "created_by" integer, "created_at" datetime, "updated_at" datetime, "deleted_at" datetime, "collection_id" integer, foreign key("created_by") references users("id") on delete set null on update no action, foreign key("data_source_id") references data_sources("id") on delete cascade on update no action, foreign key("organization_id") references organizations("id") on delete cascade on update no action, foreign key("collection_id") references "collections"("id") on delete set null);
insert into "__temp__datasets" ("id", "ulid", "organization_id", "data_source_id", "name", "slug", "description", "definition", "definition_hash", "version", "status", "created_by", "created_at", "updated_at", "deleted_at", "collection_id") select "id", "ulid", "organization_id", "data_source_id", "name", "slug", "description", "definition", "definition_hash", "version", "status", "created_by", "created_at", "updated_at", "deleted_at", "collection_id" from "datasets";
drop table "datasets";
alter table "__temp__datasets" rename to "datasets";
create index "datasets_definition_hash_index" on "datasets" ("definition_hash");
create index "datasets_organization_id_index" on "datasets" ("organization_id");
create unique index "datasets_organization_id_slug_unique" on "datasets" ("organization_id", "slug");
create unique index "datasets_ulid_unique" on "datasets" ("ulid");

-- migration: 2026_08_16_235000_create_organization_invitations_table
create table "organization_invitations" ("id" integer primary key autoincrement not null, "ulid" varchar not null, "organization_id" integer not null, "email" varchar not null, "role" varchar not null, "token" varchar not null, "invited_by" integer, "expires_at" datetime not null, "accepted_at" datetime, "created_at" datetime, "updated_at" datetime, foreign key("organization_id") references "organizations"("id") on delete cascade, foreign key("invited_by") references "users"("id") on delete set null);
create index "organization_invitations_organization_id_email_index" on "organization_invitations" ("organization_id", "email");
create index "organization_invitations_email_accepted_at_index" on "organization_invitations" ("email", "accepted_at");
create unique index "organization_invitations_ulid_unique" on "organization_invitations" ("ulid");
create unique index "organization_invitations_token_unique" on "organization_invitations" ("token");

-- migration: 2026_08_17_000100_add_timezone_to_organizations_table
alter table "organizations" add column "timezone" varchar;

-- migration: 2026_08_17_000100_create_access_grants_table
alter table "data_sources" add column "restricted" tinyint(1) not null default '0';
alter table "collections" add column "restricted" tinyint(1) not null default '0';
create table "access_grants" ("id" integer primary key autoincrement not null, "organization_id" integer not null, "subject_type" varchar not null, "subject_id" integer not null, "user_id" integer not null, "created_by" integer, "created_at" datetime, "updated_at" datetime, foreign key("organization_id") references "organizations"("id") on delete cascade, foreign key("user_id") references "users"("id") on delete cascade, foreign key("created_by") references "users"("id") on delete set null);
create unique index "access_grants_subject_type_subject_id_user_id_unique" on "access_grants" ("subject_type", "subject_id", "user_id");
create index "access_grants_organization_id_user_id_subject_type_index" on "access_grants" ("organization_id", "user_id", "subject_type");

-- migration: 2026_08_17_000100_create_public_links_table
create table "public_links" ("id" integer primary key autoincrement not null, "organization_id" integer not null, "dashboard_id" integer not null, "token" varchar not null, "enabled" tinyint(1) not null default '1', "created_by" integer, "revoked_at" datetime, "created_at" datetime, "updated_at" datetime, foreign key("organization_id") references "organizations"("id") on delete cascade, foreign key("dashboard_id") references "dashboards"("id") on delete cascade, foreign key("created_by") references "users"("id") on delete set null);
create index "public_links_dashboard_id_revoked_at_index" on "public_links" ("dashboard_id", "revoked_at");
create unique index "public_links_token_unique" on "public_links" ("token");

-- migration: 2026_08_17_001200_create_sql_snippets_table
create table "sql_snippets" ("id" integer primary key autoincrement not null, "ulid" varchar not null, "organization_id" integer not null, "name" varchar not null, "description" text, "sql" text not null, "created_by" integer, "created_at" datetime, "updated_at" datetime, "deleted_at" datetime, foreign key("organization_id") references "organizations"("id") on delete cascade, foreign key("created_by") references "users"("id") on delete set null);
create unique index "sql_snippets_organization_id_name_unique" on "sql_snippets" ("organization_id", "name");
create index "sql_snippets_organization_id_updated_at_index" on "sql_snippets" ("organization_id", "updated_at");
create unique index "sql_snippets_ulid_unique" on "sql_snippets" ("ulid");

-- migration: 2026_08_17_010000_create_usage_events_table
create table "usage_events" ("id" integer primary key autoincrement not null, "organization_id" integer not null, "user_id" integer, "channel" varchar not null, "kind" varchar not null, "subject_type" varchar not null, "subject_id" integer not null, "occurred_at" datetime not null, "meta" text, foreign key("organization_id") references "organizations"("id") on delete cascade, foreign key("user_id") references "users"("id") on delete set null);
create index "usage_events_organization_id_occurred_at_index" on "usage_events" ("organization_id", "occurred_at");
create index "usage_events_occurred_at_index" on "usage_events" ("occurred_at");
create index "usage_events_organization_id_kind_subject_type_subject_id_index" on "usage_events" ("organization_id", "kind", "subject_type", "subject_id");

-- migration: 2026_08_18_000100_create_mcp_access_tables
create table "mcp_access_tokens" ("id" integer primary key autoincrement not null, "organization_id" integer not null, "created_by" integer, "name" varchar not null, "token_prefix" varchar not null, "token_hash" varchar not null, "allowed_tools" text, "last_used_at" datetime, "revoked_at" datetime, "expires_at" datetime, "created_at" datetime, "updated_at" datetime, foreign key("organization_id") references "organizations"("id") on delete cascade, foreign key("created_by") references "users"("id") on delete set null);
create index "mcp_access_tokens_organization_id_revoked_at_index" on "mcp_access_tokens" ("organization_id", "revoked_at");
create index "mcp_access_tokens_token_prefix_index" on "mcp_access_tokens" ("token_prefix");
create unique index "mcp_access_tokens_token_hash_unique" on "mcp_access_tokens" ("token_hash");
create index "mcp_access_tokens_expires_at_index" on "mcp_access_tokens" ("expires_at");
create table "mcp_access_logs" ("id" integer primary key autoincrement not null, "token_id" integer not null, "organization_id" integer not null, "tool" varchar not null, "ok" tinyint(1) not null default '1', "duration_ms" integer, "error_code" varchar, "args_summary" text, "created_at" datetime, foreign key("token_id") references "mcp_access_tokens"("id") on delete cascade, foreign key("organization_id") references "organizations"("id") on delete cascade);
create index "mcp_access_logs_token_id_created_at_index" on "mcp_access_logs" ("token_id", "created_at");
create index "mcp_access_logs_tool_index" on "mcp_access_logs" ("tool");
create index "mcp_access_logs_created_at_index" on "mcp_access_logs" ("created_at");

-- migration: 2026_08_18_120001_add_cache_policies
alter table "organizations" add column "cache_policy" text;
alter table "data_sources" add column "cache_policy" text;
alter table "dashboards" add column "cache_policy" text;
alter table "dashboards" add column "cache_warmed_at" datetime;

-- migration: 2026_08_18_120002_create_dashboard_cache_stats_table
create table "dashboard_cache_stats" ("id" integer primary key autoincrement not null, "organization_id" integer not null, "dashboard_id" integer not null, "day" date not null, "hits" integer not null default '0', "misses" integer not null default '0', "render_ms" integer not null default '0', "created_at" datetime, "updated_at" datetime, foreign key("organization_id") references "organizations"("id") on delete cascade);
create unique index "dashboard_cache_stats_bucket" on "dashboard_cache_stats" ("organization_id", "dashboard_id", "day");
create index "dashboard_cache_stats_day_index" on "dashboard_cache_stats" ("day");

-- migration: 2026_08_18_120003_add_materialization_to_datasets_table
alter table "datasets" add column "materialization" text;

-- migration: 2026_08_18_130000_create_notification_channels_table
create table "notification_channels" ("id" integer primary key autoincrement not null, "ulid" varchar not null, "organization_id" integer not null, "type" varchar not null, "name" varchar not null, "config" text, "enabled" tinyint(1) not null default '1', "last_delivery_at" datetime, "last_error" text, "last_error_at" datetime, "created_by" integer, "created_at" datetime, "updated_at" datetime, "deleted_at" datetime, foreign key("organization_id") references "organizations"("id") on delete cascade, foreign key("created_by") references "users"("id") on delete set null);
create index "notification_channels_organization_id_enabled_index" on "notification_channels" ("organization_id", "enabled");
create index "notification_channels_organization_id_type_index" on "notification_channels" ("organization_id", "type");
create unique index "notification_channels_ulid_unique" on "notification_channels" ("ulid");

-- migration: 2026_08_18_130001_add_channel_targets_to_notifications
create table "dashboard_subscription_channels" ("id" integer primary key autoincrement not null, "dashboard_subscription_id" integer not null, "notification_channel_id" integer not null, foreign key("dashboard_subscription_id") references "dashboard_subscriptions"("id") on delete cascade, foreign key("notification_channel_id") references "notification_channels"("id") on delete cascade);
create unique index "dashboard_subscription_channels_unique" on "dashboard_subscription_channels" ("dashboard_subscription_id", "notification_channel_id");
create index "dashboard_subscription_channels_channel_idx" on "dashboard_subscription_channels" ("notification_channel_id");
create table "widget_alert_channels" ("id" integer primary key autoincrement not null, "widget_alert_id" integer not null, "notification_channel_id" integer not null, foreign key("widget_alert_id") references "widget_alerts"("id") on delete cascade, foreign key("notification_channel_id") references "notification_channels"("id") on delete cascade);
create unique index "widget_alert_channels_unique" on "widget_alert_channels" ("widget_alert_id", "notification_channel_id");
create index "widget_alert_channels_channel_idx" on "widget_alert_channels" ("notification_channel_id");
alter table "dashboard_subscriptions" add column "attachments" text;

-- migration: 2026_08_18_140000_add_query_run_indexes
create index "query_runs_org_exec_ms_index" on "query_runs" ("organization_id", "exec_ms");
create index "query_runs_org_source_created_index" on "query_runs" ("organization_id", "data_source_id", "created_at");
create index "query_runs_org_user_created_index" on "query_runs" ("organization_id", "user_id", "created_at");
create index "query_runs_created_at_index" on "query_runs" ("created_at");

-- migration: 2026_08_18_140001_add_trash_columns_to_soft_deleting_tables
alter table "dashboards" add column "deleted_by" integer;
create index "dashboards_org_deleted_at_index" on "dashboards" ("organization_id", "deleted_at");
alter table "widgets" add column "deleted_by" integer;
create index "widgets_org_deleted_at_index" on "widgets" ("organization_id", "deleted_at");
alter table "datasets" add column "deleted_by" integer;
create index "datasets_org_deleted_at_index" on "datasets" ("organization_id", "deleted_at");
alter table "data_sources" add column "deleted_by" integer;
create index "data_sources_org_deleted_at_index" on "data_sources" ("organization_id", "deleted_at");
alter table "collections" add column "deleted_by" integer;
create index "collections_org_deleted_at_index" on "collections" ("organization_id", "deleted_at");
alter table "sql_snippets" add column "deleted_by" integer;
create index "sql_snippets_org_deleted_at_index" on "sql_snippets" ("organization_id", "deleted_at");
alter table "widget_alerts" add column "deleted_by" integer;
create index "widget_alerts_org_deleted_at_index" on "widget_alerts" ("organization_id", "deleted_at");
alter table "dashboard_subscriptions" add column "deleted_by" integer;
create index "dashboard_subscriptions_org_deleted_at_index" on "dashboard_subscriptions" ("organization_id", "deleted_at");

-- migration: 2026_08_18_150001_create_browse_tables
create table "browse_tables" ("id" integer primary key autoincrement not null, "organization_id" integer not null, "data_source_id" integer not null, "schema_name" varchar, "table_name" varchar not null, "table_type" varchar not null default 'table', "row_estimate" integer, "columns_count" integer not null default '0', "columns_json" text, "search_text" text not null, "synced_at" datetime, "created_at" datetime, "updated_at" datetime, foreign key("organization_id") references "organizations"("id") on delete cascade, foreign key("data_source_id") references "data_sources"("id") on delete cascade);
create unique index "browse_tables_source_name" on "browse_tables" ("data_source_id", "table_name");
create index "browse_tables_org_name" on "browse_tables" ("organization_id", "table_name");
create table "xray_runs" ("id" integer primary key autoincrement not null, "organization_id" integer not null, "dashboard_id" integer not null, "dataset_id" integer, "dataset_generated" tinyint(1) not null default '0', "widget_ulids" text not null, "source_table" varchar, "created_by" integer, "created_at" datetime, "updated_at" datetime, foreign key("organization_id") references "organizations"("id") on delete cascade, foreign key("dashboard_id") references "dashboards"("id") on delete cascade, foreign key("dataset_id") references "datasets"("id") on delete set null, foreign key("created_by") references "users"("id") on delete set null);
create unique index "xray_runs_dashboard_id_unique" on "xray_runs" ("dashboard_id");

-- migration: 2026_08_18_180001_add_warehouse_credentials_to_data_sources_table
alter table "data_sources" add column "credentials" text;

-- migration: 2026_08_18_200001_add_trash_columns_to_notification_channels
alter table "notification_channels" add column "deleted_by" integer;
create index "notification_channels_org_deleted_at_index" on "notification_channels" ("organization_id", "deleted_at");

-- migration: 2026_08_19_100001_create_table_metadata_tables
create table "table_metadata" ("id" integer primary key autoincrement not null, "organization_id" integer not null, "data_source_id" integer not null, "table_name" varchar not null, "display_name" varchar, "description" varchar, "is_hidden" tinyint(1) not null default '0', "label_column" varchar, "orphaned_at" datetime, "created_at" datetime, "updated_at" datetime, foreign key("organization_id") references "organizations"("id") on delete cascade, foreign key("data_source_id") references "data_sources"("id") on delete cascade);
create unique index "table_metadata_source_name" on "table_metadata" ("data_source_id", "table_name");
create index "table_metadata_org_source" on "table_metadata" ("organization_id", "data_source_id");
create table "column_metadata" ("id" integer primary key autoincrement not null, "organization_id" integer not null, "data_source_id" integer not null, "table_name" varchar not null, "column_name" varchar not null, "display_name" varchar, "description" varchar, "is_hidden" tinyint(1) not null default '0', "semantic_type" varchar, "format_options" text, "fk_table" varchar, "fk_key_column" varchar, "fk_label_column" varchar, "orphaned_at" datetime, "created_at" datetime, "updated_at" datetime, foreign key("organization_id") references "organizations"("id") on delete cascade, foreign key("data_source_id") references "data_sources"("id") on delete cascade);
create unique index "column_metadata_source_table_column" on "column_metadata" ("data_source_id", "table_name", "column_name");
create index "column_metadata_org_source" on "column_metadata" ("organization_id", "data_source_id");

-- migration: 2026_08_19_110001_create_timeline_tables
create table "timelines" ("id" integer primary key autoincrement not null, "ulid" varchar not null, "organization_id" integer not null, "name" varchar not null, "description" varchar, "icon" varchar not null default 'flag', "color" varchar not null default 'var(--c-1)', "archived" tinyint(1) not null default '0', "dataset_id" integer, "dashboard_id" integer, "created_by" integer, "created_at" datetime, "updated_at" datetime, "deleted_at" datetime, "deleted_by" integer, foreign key("organization_id") references "organizations"("id") on delete cascade, foreign key("dataset_id") references "datasets"("id") on delete cascade, foreign key("dashboard_id") references "dashboards"("id") on delete cascade, foreign key("created_by") references "users"("id") on delete set null);
create index "timelines_organization_id_archived_deleted_at_index" on "timelines" ("organization_id", "archived", "deleted_at");
create index "timelines_organization_id_deleted_at_index" on "timelines" ("organization_id", "deleted_at");
create index "timelines_dashboard_id_index" on "timelines" ("dashboard_id");
create index "timelines_dataset_id_index" on "timelines" ("dataset_id");
create unique index "timelines_ulid_unique" on "timelines" ("ulid");
create table "timeline_events" ("id" integer primary key autoincrement not null, "ulid" varchar not null, "organization_id" integer not null, "timeline_id" integer not null, "title" varchar not null, "description" varchar, "icon" varchar, "color" varchar, "occurred_at" datetime not null, "all_day" tinyint(1) not null default '1', "created_by" integer, "created_at" datetime, "updated_at" datetime, "deleted_at" datetime, "deleted_by" integer, foreign key("organization_id") references "organizations"("id") on delete cascade, foreign key("timeline_id") references "timelines"("id") on delete cascade, foreign key("created_by") references "users"("id") on delete set null);
create index "timeline_events_organization_id_occurred_at_index" on "timeline_events" ("organization_id", "occurred_at");
create index "timeline_events_timeline_id_occurred_at_index" on "timeline_events" ("timeline_id", "occurred_at");
create index "timeline_events_organization_id_deleted_at_index" on "timeline_events" ("organization_id", "deleted_at");
create unique index "timeline_events_ulid_unique" on "timeline_events" ("ulid");

-- migration: 2026_08_19_110002_add_timeline_columns_to_dashboards_and_organizations
alter table "organizations" add column "timelines_epoch" integer;
alter table "dashboards" add column "timelines_json" text;

-- migration: 2026_08_19_120001_create_favorites_table
create table "favorites" ("id" integer primary key autoincrement not null, "organization_id" integer not null, "user_id" integer not null, "subject_type" varchar not null, "subject_id" integer not null, "created_at" datetime, foreign key("organization_id") references "organizations"("id") on delete cascade, foreign key("user_id") references "users"("id") on delete cascade);
create unique index "favorites_subject_unique" on "favorites" ("user_id", "subject_type", "subject_id");
create index "favorites_organization_id_user_id_subject_type_index" on "favorites" ("organization_id", "user_id", "subject_type");

-- migration: 2026_08_19_120002_create_pinned_items_table
create table "pinned_items" ("id" integer primary key autoincrement not null, "organization_id" integer not null, "collection_id" integer, "subject_type" varchar not null, "subject_id" integer not null, "position" integer not null default '0', "pinned_by" integer, "created_at" datetime, "updated_at" datetime, foreign key("organization_id") references "organizations"("id") on delete cascade, foreign key("collection_id") references "collections"("id") on delete cascade, foreign key("pinned_by") references "users"("id") on delete set null);
create unique index "pins_subject_unique" on "pinned_items" ("organization_id", "subject_type", "subject_id");
create index "pinned_items_organization_id_collection_id_position_index" on "pinned_items" ("organization_id", "collection_id", "position");

-- migration: 2026_08_19_120003_add_verification_to_dashboards_and_datasets
alter table "dashboards" add column "verified_at" datetime;
alter table "dashboards" add column "verified_by" integer;
create table "__temp__dashboards" ("id" integer primary key autoincrement not null, "ulid" varchar not null, "organization_id" integer not null, "name" varchar not null, "slug" varchar not null, "description" text, "layout_json" text not null default ('[]'), "filters_json" text not null default ('[]'), "published_version_id" integer, "published_at" datetime, "draft_updated_at" datetime, "created_by" integer, "created_at" datetime, "updated_at" datetime, "deleted_at" datetime, "refresh_interval_s" integer, "collection_id" integer, "cache_policy" text, "cache_warmed_at" datetime, "deleted_by" integer, "timelines_json" text, "verified_at" datetime, "verified_by" integer, foreign key("collection_id") references collections("id") on delete set null on update no action, foreign key("created_by") references users("id") on delete set null on update no action, foreign key("organization_id") references organizations("id") on delete cascade on update no action, foreign key("published_version_id") references dashboard_versions("id") on delete set null on update no action, foreign key("verified_by") references "users"("id") on delete set null);
insert into "__temp__dashboards" ("id", "ulid", "organization_id", "name", "slug", "description", "layout_json", "filters_json", "published_version_id", "published_at", "draft_updated_at", "created_by", "created_at", "updated_at", "deleted_at", "refresh_interval_s", "collection_id", "cache_policy", "cache_warmed_at", "deleted_by", "timelines_json", "verified_at", "verified_by") select "id", "ulid", "organization_id", "name", "slug", "description", "layout_json", "filters_json", "published_version_id", "published_at", "draft_updated_at", "created_by", "created_at", "updated_at", "deleted_at", "refresh_interval_s", "collection_id", "cache_policy", "cache_warmed_at", "deleted_by", "timelines_json", "verified_at", "verified_by" from "dashboards";
drop table "dashboards";
alter table "__temp__dashboards" rename to "dashboards";
create index "dashboards_org_deleted_at_index" on "dashboards" ("organization_id", "deleted_at");
create index "dashboards_organization_id_name_index" on "dashboards" ("organization_id", "name");
create unique index "dashboards_organization_id_slug_unique" on "dashboards" ("organization_id", "slug");
create unique index "dashboards_ulid_unique" on "dashboards" ("ulid");
alter table "dashboards" add column "verification_note" varchar;
alter table "dashboards" add column "verification_revoked_at" datetime;
alter table "dashboards" add column "verification_revoked_reason" varchar;
create index "dashboards_verified_index" on "dashboards" ("organization_id", "verified_at");
alter table "datasets" add column "verified_at" datetime;
alter table "datasets" add column "verified_by" integer;
create table "__temp__datasets" ("id" integer primary key autoincrement not null, "ulid" varchar not null, "organization_id" integer not null, "data_source_id" integer not null, "name" varchar not null, "slug" varchar not null, "description" text, "definition" text not null, "definition_hash" varchar not null, "version" integer not null default ('1'), "status" varchar not null default ('draft'), "created_by" integer, "created_at" datetime, "updated_at" datetime, "deleted_at" datetime, "collection_id" integer, "materialization" text, "deleted_by" integer, "verified_at" datetime, "verified_by" integer, foreign key("collection_id") references collections("id") on delete set null on update no action, foreign key("organization_id") references organizations("id") on delete cascade on update no action, foreign key("data_source_id") references data_sources("id") on delete cascade on update no action, foreign key("created_by") references users("id") on delete set null on update no action, foreign key("verified_by") references "users"("id") on delete set null);
insert into "__temp__datasets" ("id", "ulid", "organization_id", "data_source_id", "name", "slug", "description", "definition", "definition_hash", "version", "status", "created_by", "created_at", "updated_at", "deleted_at", "collection_id", "materialization", "deleted_by", "verified_at", "verified_by") select "id", "ulid", "organization_id", "data_source_id", "name", "slug", "description", "definition", "definition_hash", "version", "status", "created_by", "created_at", "updated_at", "deleted_at", "collection_id", "materialization", "deleted_by", "verified_at", "verified_by" from "datasets";
drop table "datasets";
alter table "__temp__datasets" rename to "datasets";
create index "datasets_definition_hash_index" on "datasets" ("definition_hash");
create index "datasets_org_deleted_at_index" on "datasets" ("organization_id", "deleted_at");
create index "datasets_organization_id_index" on "datasets" ("organization_id");
create unique index "datasets_organization_id_slug_unique" on "datasets" ("organization_id", "slug");
create unique index "datasets_ulid_unique" on "datasets" ("ulid");
alter table "datasets" add column "verification_note" varchar;
alter table "datasets" add column "verification_revoked_at" datetime;
alter table "datasets" add column "verification_revoked_reason" varchar;
create index "datasets_verified_index" on "datasets" ("organization_id", "verified_at");

-- migration: 2026_08_19_120004_create_verification_events_table
create table "verification_events" ("id" integer primary key autoincrement not null, "organization_id" integer not null, "subject_type" varchar not null, "subject_id" integer not null, "action" varchar not null, "reason" varchar, "note" varchar, "actor_id" integer, "occurred_at" datetime not null, foreign key("organization_id") references "organizations"("id") on delete cascade, foreign key("actor_id") references "users"("id") on delete set null);
create index "verification_events_subject_index" on "verification_events" ("organization_id", "subject_type", "subject_id", "occurred_at");

-- migration: 2026_08_19_130000_create_onboarding_states_table
create table "onboarding_states" ("id" integer primary key autoincrement not null, "ulid" varchar not null, "organization_id" integer not null, "user_id" integer not null, "steps" text, "started_at" datetime, "skipped_at" datetime, "completed_at" datetime, "sample_data_at" datetime, "created_at" datetime, "updated_at" datetime, foreign key("organization_id") references "organizations"("id") on delete cascade, foreign key("user_id") references "users"("id") on delete cascade);
create unique index "onboarding_states_organization_id_user_id_unique" on "onboarding_states" ("organization_id", "user_id");
create unique index "onboarding_states_ulid_unique" on "onboarding_states" ("ulid");

-- migration: 2026_08_19_150001_create_dataset_rollups_table
create table "dataset_rollups" ("id" integer primary key autoincrement not null, "ulid" varchar not null, "organization_id" integer not null, "dataset_id" integer not null, "created_by" integer, "name" varchar not null, "definition" text not null, "schedule" text, "status" varchar not null default 'idle', "last_run_at" datetime, "last_row_count" integer, "error" varchar, "token" varchar, "columns" text, "timezone" varchar, "definition_hash" varchar, "created_at" datetime, "updated_at" datetime, foreign key("organization_id") references "organizations"("id") on delete cascade, foreign key("dataset_id") references "datasets"("id") on delete cascade, foreign key("created_by") references "users"("id") on delete set null);
create index "dataset_rollups_organization_id_dataset_id_index" on "dataset_rollups" ("organization_id", "dataset_id");
create index "dataset_rollups_last_run_at_index" on "dataset_rollups" ("last_run_at");
create unique index "dataset_rollups_dataset_id_name_unique" on "dataset_rollups" ("dataset_id", "name");
create unique index "dataset_rollups_ulid_unique" on "dataset_rollups" ("ulid");

-- migration: 2026_08_19_160001_create_sso_connections_table
create table "sso_connections" ("id" integer primary key autoincrement not null, "organization_id" integer not null, "ulid" varchar not null, "enabled" tinyint(1) not null default '0', "idp_entity_id" varchar, "idp_sso_url" text, "idp_slo_url" text, "idp_certificates" text, "nameid_format" varchar not null default 'urn:oasis:names:tc:SAML:1.1:nameid-format:emailAddress', "sp_certificate" text, "sp_private_key" text, "request_binding" varchar not null default 'redirect', "want_assertions_signed" tinyint(1) not null default '1', "want_response_signed" tinyint(1) not null default '0', "sign_authn_requests" tinyint(1) not null default '0', "allow_idp_initiated" tinyint(1) not null default '0', "clock_skew_s" integer not null default '60', "jit_provisioning" tinyint(1) not null default '1', "attribute_map" text, "group_role_map" text, "default_role" varchar not null default 'viewer', "last_login_at" datetime, "created_at" datetime, "updated_at" datetime, foreign key("organization_id") references "organizations"("id") on delete cascade);
create unique index "sso_connections_organization_id_unique" on "sso_connections" ("organization_id");
create unique index "sso_connections_ulid_unique" on "sso_connections" ("ulid");

-- migration: 2026_08_19_160002_create_scim_tables
create table "scim_tokens" ("id" integer primary key autoincrement not null, "organization_id" integer not null, "created_by" integer, "name" varchar not null, "token_prefix" varchar not null, "token_hash" varchar not null, "last_used_at" datetime, "revoked_at" datetime, "expires_at" datetime, "created_at" datetime, "updated_at" datetime, foreign key("organization_id") references "organizations"("id") on delete cascade, foreign key("created_by") references "users"("id") on delete set null);
create index "scim_tokens_organization_id_revoked_at_index" on "scim_tokens" ("organization_id", "revoked_at");
create index "scim_tokens_token_prefix_index" on "scim_tokens" ("token_prefix");
create unique index "scim_tokens_token_hash_unique" on "scim_tokens" ("token_hash");
create index "scim_tokens_expires_at_index" on "scim_tokens" ("expires_at");
create table "scim_groups" ("id" integer primary key autoincrement not null, "organization_id" integer not null, "ulid" varchar not null, "display_name" varchar not null, "external_id" varchar, "created_at" datetime, "updated_at" datetime, foreign key("organization_id") references "organizations"("id") on delete cascade);
create unique index "scim_groups_organization_id_display_name_unique" on "scim_groups" ("organization_id", "display_name");
create index "scim_groups_organization_id_external_id_index" on "scim_groups" ("organization_id", "external_id");
create unique index "scim_groups_ulid_unique" on "scim_groups" ("ulid");
create table "scim_group_user" ("id" integer primary key autoincrement not null, "scim_group_id" integer not null, "user_id" integer not null, "created_at" datetime, "updated_at" datetime, foreign key("scim_group_id") references "scim_groups"("id") on delete cascade, foreign key("user_id") references "users"("id") on delete cascade);
create unique index "scim_group_user_scim_group_id_user_id_unique" on "scim_group_user" ("scim_group_id", "user_id");
create index "scim_group_user_user_id_index" on "scim_group_user" ("user_id");

-- migration: 2026_08_19_160003_add_provisioning_columns_to_memberships
alter table "organization_user" add column "provision_source" varchar not null default 'local';
alter table "organization_user" add column "external_id" varchar;
alter table "organization_user" add column "deactivated_at" datetime;
create index "organization_user_org_live_idx" on "organization_user" ("organization_id", "deactivated_at");
create index "organization_user_org_ext_idx" on "organization_user" ("organization_id", "external_id");
alter table "users" add column "deactivated_at" datetime;
create index "users_deactivated_at_index" on "users" ("deactivated_at");

-- migration: 2026_08_19_170001_add_assistant_flags_to_embed_channels
alter table "embed_tokens" add column "ai_enabled" tinyint(1) not null default '0';
alter table "public_links" add column "ai_enabled" tinyint(1) not null default '0';

-- migration: 2026_08_19_170002_create_organization_llm_keys_table
create table "organization_llm_keys" ("id" integer primary key autoincrement not null, "organization_id" integer not null, "provider" varchar not null, "encrypted_key" text, "key_suffix" varchar not null default '', "default_model" varchar, "updated_by" integer, "created_at" datetime, "updated_at" datetime, foreign key("organization_id") references "organizations"("id") on delete cascade, foreign key("updated_by") references "users"("id") on delete set null);
create unique index "organization_llm_keys_organization_id_provider_unique" on "organization_llm_keys" ("organization_id", "provider");

-- migration: 2026_08_19_170003_create_ai_usage_counters_table
create table "ai_usage_counters" ("id" integer primary key autoincrement not null, "organization_id" integer not null, "period" varchar not null, "surface" varchar not null, "questions" integer not null default '0', "input_tokens" integer not null default '0', "output_tokens" integer not null default '0', "created_at" datetime, "updated_at" datetime, foreign key("organization_id") references "organizations"("id") on delete cascade);
create unique index "ai_usage_counters_organization_id_period_surface_unique" on "ai_usage_counters" ("organization_id", "period", "surface");

-- migration: 2026_08_19_170004_add_insight_mode_to_dashboard_subscriptions
alter table "dashboard_subscriptions" add column "mode" varchar not null default 'digest';
alter table "dashboard_subscriptions" add column "insight_json" text;

-- migration: 2026_08_20_100001_rename_hidden_to_is_hidden_on_metadata_tables

-- migration: 2026_09_08_210000_create_solution_installations_table
create table "solution_installations" ("id" integer primary key autoincrement not null, "organization_id" integer not null, "key" varchar not null, "resources" text not null, "created_at" datetime, "updated_at" datetime, foreign key("organization_id") references "organizations"("id") on delete cascade);
create unique index "solution_installations_organization_id_key_unique" on "solution_installations" ("organization_id", "key");

-- migration: 2026_09_09_010000_create_upload_imports_table
create table "upload_imports" ("id" integer primary key autoincrement not null, "ulid" varchar not null, "organization_id" integer not null, "data_source_id" integer, "created_by" integer, "table_name" varchar not null, "file_name" varchar not null, "file_hash" varchar not null, "sheet_name" varchar, "mode" varchar not null, "row_count" integer not null, "columns" text not null, "created_at" datetime, "updated_at" datetime, foreign key("organization_id") references "organizations"("id") on delete cascade, foreign key("data_source_id") references "data_sources"("id") on delete set null, foreign key("created_by") references "users"("id") on delete set null);
create index "upload_imports_organization_id_table_name_id_index" on "upload_imports" ("organization_id", "table_name", "id");
create unique index "upload_imports_ulid_unique" on "upload_imports" ("ulid");

-- migration: 2026_09_09_030000_create_access_groups_tables
create table "access_groups" ("id" integer primary key autoincrement not null, "ulid" varchar not null, "organization_id" integer not null, "name" varchar not null, "description" varchar, "created_at" datetime, "updated_at" datetime, foreign key("organization_id") references "organizations"("id") on delete cascade);
create unique index "access_groups_organization_id_name_unique" on "access_groups" ("organization_id", "name");
create unique index "access_groups_organization_id_id_unique" on "access_groups" ("organization_id", "id");
create unique index "access_groups_ulid_unique" on "access_groups" ("ulid");
create table "access_group_members" ("organization_id" integer not null, "access_group_id" integer not null, "user_id" integer not null, foreign key("organization_id", "access_group_id") references "access_groups"("organization_id", "id") on delete cascade, foreign key("organization_id", "user_id") references "organization_user"("organization_id", "user_id") on delete cascade, primary key ("access_group_id", "user_id"));
create index "agm_member_idx" on "access_group_members" ("organization_id", "user_id");
create table "group_access_grants" ("id" integer primary key autoincrement not null, "organization_id" integer not null, "access_group_id" integer not null, "subject_type" varchar not null, "subject_id" integer not null, "created_by" integer, "created_at" datetime, "updated_at" datetime, foreign key("created_by") references "users"("id") on delete set null, foreign key("organization_id", "access_group_id") references "access_groups"("organization_id", "id") on delete cascade);
create unique index "gag_subject_group_unique" on "group_access_grants" ("subject_type", "subject_id", "access_group_id");
create index "gag_subject_idx" on "group_access_grants" ("organization_id", "subject_type", "subject_id");

-- migration: 2026_09_09_050000_add_access_grant_permissions
alter table "access_grants" add column "permission" varchar not null default 'edit';
alter table "group_access_grants" add column "permission" varchar not null default 'edit';

-- migration: 2026_09_09_060000_create_data_source_row_security
alter table "data_sources" add column "row_security_enabled" tinyint(1) not null default '0';
create unique index "ds_row_security_org_unique" on "data_sources" ("organization_id", "id");
create table "data_source_row_rules" ("id" integer primary key autoincrement not null, "organization_id" integer not null, "data_source_id" integer not null, "schema_name" varchar not null default '', "table_name" varchar not null, "mode" varchar not null, "column_name" varchar, "created_at" datetime, "updated_at" datetime, foreign key("organization_id", "data_source_id") references "data_sources"("organization_id", "id") on delete cascade);
create unique index "dsrr_table_unique" on "data_source_row_rules" ("data_source_id", "schema_name", "table_name");
create unique index "dsrr_org_unique" on "data_source_row_rules" ("organization_id", "id");
create table "data_source_row_grants" ("id" integer primary key autoincrement not null, "organization_id" integer not null, "row_rule_id" integer not null, "user_id" integer, "access_group_id" integer, "allowed_values" text not null, "created_at" datetime, "updated_at" datetime, foreign key("organization_id", "row_rule_id") references "data_source_row_rules"("organization_id", "id") on delete cascade, foreign key("organization_id", "user_id") references "organization_user"("organization_id", "user_id") on delete cascade, foreign key("organization_id", "access_group_id") references "access_groups"("organization_id", "id") on delete cascade);
create unique index "dsrg_user_unique" on "data_source_row_grants" ("row_rule_id", "user_id");
create unique index "dsrg_group_unique" on "data_source_row_grants" ("row_rule_id", "access_group_id");

-- migration: 2026_09_09_070000_add_row_security_connection_review
alter table "data_sources" add column "row_security_connection_hash" varchar;
alter table "organizations" add column "row_security_enforced" tinyint(1) not null default '0';
update "organizations" set "row_security_enforced" = 1 where "id" in (select "organization_id" from "data_sources" where "row_security_enabled" = 1);

-- migration: 2026_09_09_080000_bind_import_history_to_storage
alter table "upload_imports" add column "storage_fingerprint" varchar;
create index "upload_imports_storage_table_index" on "upload_imports" ("organization_id", "storage_fingerprint", "table_name", "id");

-- migration: 2026_09_09_090000_bind_notification_execution_principals
alter table "widget_alerts" add column "run_as_user_id" integer;
create table "__temp__widget_alerts" ("id" integer primary key autoincrement not null, "ulid" varchar not null, "organization_id" integer not null, "widget_id" integer not null, "metric_path" varchar not null, "operator" varchar not null, "threshold" numeric not null, "aggregation" varchar not null default ('first'), "recipients" text not null, "cooldown_minutes" integer not null default ('60'), "enabled" tinyint(1) not null default ('1'), "last_triggered_at" datetime, "last_value" numeric, "created_by" integer, "created_at" datetime, "updated_at" datetime, "deleted_at" datetime, "deleted_by" integer, "run_as_user_id" integer, foreign key("created_by") references users("id") on delete set null on update no action, foreign key("widget_id") references widgets("id") on delete cascade on update no action, foreign key("organization_id") references organizations("id") on delete cascade on update no action, foreign key("run_as_user_id") references "users"("id") on delete set null);
insert into "__temp__widget_alerts" ("id", "ulid", "organization_id", "widget_id", "metric_path", "operator", "threshold", "aggregation", "recipients", "cooldown_minutes", "enabled", "last_triggered_at", "last_value", "created_by", "created_at", "updated_at", "deleted_at", "deleted_by", "run_as_user_id") select "id", "ulid", "organization_id", "widget_id", "metric_path", "operator", "threshold", "aggregation", "recipients", "cooldown_minutes", "enabled", "last_triggered_at", "last_value", "created_by", "created_at", "updated_at", "deleted_at", "deleted_by", "run_as_user_id" from "widget_alerts";
drop table "widget_alerts";
alter table "__temp__widget_alerts" rename to "widget_alerts";
create index "widget_alerts_enabled_index" on "widget_alerts" ("enabled");
create index "widget_alerts_org_deleted_at_index" on "widget_alerts" ("organization_id", "deleted_at");
create index "widget_alerts_organization_id_widget_id_index" on "widget_alerts" ("organization_id", "widget_id");
create unique index "widget_alerts_ulid_unique" on "widget_alerts" ("ulid");
alter table "widget_alerts" add column "execution_bound" tinyint(1) not null default '0';
alter table "dashboard_subscriptions" add column "run_as_user_id" integer;
create table "__temp__dashboard_subscriptions" ("id" integer primary key autoincrement not null, "ulid" varchar not null, "organization_id" integer not null, "dashboard_id" integer not null, "recipients" text not null, "schedule_kind" varchar not null, "hour" integer not null, "weekday" integer, "monthday" integer, "timezone" varchar not null default ('UTC'), "enabled" tinyint(1) not null default ('1'), "last_sent_at" datetime, "created_by" integer, "created_at" datetime, "updated_at" datetime, "deleted_at" datetime, "attachments" text, "deleted_by" integer, "mode" varchar not null default ('digest'), "insight_json" text, "run_as_user_id" integer, foreign key("created_by") references users("id") on delete set null on update no action, foreign key("dashboard_id") references dashboards("id") on delete cascade on update no action, foreign key("organization_id") references organizations("id") on delete cascade on update no action, foreign key("run_as_user_id") references "users"("id") on delete set null);
insert into "__temp__dashboard_subscriptions" ("id", "ulid", "organization_id", "dashboard_id", "recipients", "schedule_kind", "hour", "weekday", "monthday", "timezone", "enabled", "last_sent_at", "created_by", "created_at", "updated_at", "deleted_at", "attachments", "deleted_by", "mode", "insight_json", "run_as_user_id") select "id", "ulid", "organization_id", "dashboard_id", "recipients", "schedule_kind", "hour", "weekday", "monthday", "timezone", "enabled", "last_sent_at", "created_by", "created_at", "updated_at", "deleted_at", "attachments", "deleted_by", "mode", "insight_json", "run_as_user_id" from "dashboard_subscriptions";
drop table "dashboard_subscriptions";
alter table "__temp__dashboard_subscriptions" rename to "dashboard_subscriptions";
create index "dashboard_subscriptions_enabled_schedule_kind_index" on "dashboard_subscriptions" ("enabled", "schedule_kind");
create index "dashboard_subscriptions_org_deleted_at_index" on "dashboard_subscriptions" ("organization_id", "deleted_at");
create index "dashboard_subscriptions_organization_id_dashboard_id_index" on "dashboard_subscriptions" ("organization_id", "dashboard_id");
create unique index "dashboard_subscriptions_ulid_unique" on "dashboard_subscriptions" ("ulid");
alter table "dashboard_subscriptions" add column "execution_bound" tinyint(1) not null default '0';
alter table "widget_alerts" add column "last_value_scope_hash" varchar;

-- migration: 2026_09_09_100000_bind_query_run_connection_settings
alter table "query_runs" add column "source_fingerprint" varchar;

-- migration: 2026_09_09_110000_expand_alert_aggregation
create table "__temp__widget_alerts" ("id" integer primary key autoincrement not null, "ulid" varchar not null, "organization_id" integer not null, "widget_id" integer not null, "metric_path" varchar not null, "operator" varchar not null, "threshold" numeric not null, "aggregation" varchar not null default 'first', "recipients" text not null, "cooldown_minutes" integer not null default ('60'), "enabled" tinyint(1) not null default ('1'), "last_triggered_at" datetime, "last_value" numeric, "created_by" integer, "created_at" datetime, "updated_at" datetime, "deleted_at" datetime, "deleted_by" integer, "run_as_user_id" integer, "execution_bound" tinyint(1) not null default ('0'), "last_value_scope_hash" varchar, foreign key("run_as_user_id") references users("id") on delete set null on update no action, foreign key("organization_id") references organizations("id") on delete cascade on update no action, foreign key("widget_id") references widgets("id") on delete cascade on update no action, foreign key("created_by") references users("id") on delete set null on update no action);
insert into "__temp__widget_alerts" ("id", "ulid", "organization_id", "widget_id", "metric_path", "operator", "threshold", "aggregation", "recipients", "cooldown_minutes", "enabled", "last_triggered_at", "last_value", "created_by", "created_at", "updated_at", "deleted_at", "deleted_by", "run_as_user_id", "execution_bound", "last_value_scope_hash") select "id", "ulid", "organization_id", "widget_id", "metric_path", "operator", "threshold", "aggregation", "recipients", "cooldown_minutes", "enabled", "last_triggered_at", "last_value", "created_by", "created_at", "updated_at", "deleted_at", "deleted_by", "run_as_user_id", "execution_bound", "last_value_scope_hash" from "widget_alerts";
drop table "widget_alerts";
alter table "__temp__widget_alerts" rename to "widget_alerts";
create index "widget_alerts_enabled_index" on "widget_alerts" ("enabled");
create index "widget_alerts_org_deleted_at_index" on "widget_alerts" ("organization_id", "deleted_at");
create index "widget_alerts_organization_id_widget_id_index" on "widget_alerts" ("organization_id", "widget_id");
create unique index "widget_alerts_ulid_unique" on "widget_alerts" ("ulid");

-- migration: 2026_09_09_120000_add_alert_evaluation_status
alter table "widget_alerts" add column "last_evaluation" text;

-- migration: 2026_09_09_130000_add_subscription_delivery_status
alter table "dashboard_subscriptions" add column "last_delivery" text;

-- migration: 2026_09_09_140000_create_demo_sessions
alter table "users" add column "demo_expires_at" datetime;
create table "demo_sessions" ("id" integer primary key autoincrement not null, "organization_id" integer not null, "user_id" integer not null, "database_path" varchar not null, "dashboard_ulid" varchar not null, "expires_at" datetime not null, "created_at" datetime, "updated_at" datetime, foreign key("organization_id") references "organizations"("id") on delete cascade, foreign key("user_id") references "users"("id") on delete cascade);
create unique index "demo_sessions_organization_id_unique" on "demo_sessions" ("organization_id");
create unique index "demo_sessions_user_id_unique" on "demo_sessions" ("user_id");
create index "demo_sessions_expires_at_index" on "demo_sessions" ("expires_at");

-- migration: 2026_09_09_150000_add_operational_monitoring_to_memberships
alter table "organization_user" add column "operational_monitoring" tinyint(1) not null default '0';
alter table "organization_user" add column "monitoring_granted_at" datetime;
alter table "organization_user" add column "monitoring_granted_by" integer;
create table "__temp__organization_user" ("id" integer primary key autoincrement not null, "organization_id" integer not null, "user_id" integer not null, "role" varchar not null, "invited_at" datetime, "joined_at" datetime, "created_at" datetime, "updated_at" datetime, "provision_source" varchar not null default ('local'), "external_id" varchar, "deactivated_at" datetime, "operational_monitoring" tinyint(1) not null default '0', "monitoring_granted_at" datetime, "monitoring_granted_by" integer, foreign key("user_id") references users("id") on delete cascade on update no action, foreign key("organization_id") references organizations("id") on delete cascade on update no action, foreign key("monitoring_granted_by") references "users"("id") on delete set null);
insert into "__temp__organization_user" ("id", "organization_id", "user_id", "role", "invited_at", "joined_at", "created_at", "updated_at", "provision_source", "external_id", "deactivated_at", "operational_monitoring", "monitoring_granted_at", "monitoring_granted_by") select "id", "organization_id", "user_id", "role", "invited_at", "joined_at", "created_at", "updated_at", "provision_source", "external_id", "deactivated_at", "operational_monitoring", "monitoring_granted_at", "monitoring_granted_by" from "organization_user";
drop table "organization_user";
alter table "__temp__organization_user" rename to "organization_user";
create index "organization_user_org_ext_idx" on "organization_user" ("organization_id", "external_id");
create index "organization_user_org_live_idx" on "organization_user" ("organization_id", "deactivated_at");
create unique index "organization_user_organization_id_user_id_unique" on "organization_user" ("organization_id", "user_id");

-- migration: 2026_09_09_180000_add_intent_to_onboarding_states
alter table "onboarding_states" add column "intent" varchar;
