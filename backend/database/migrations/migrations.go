// Package migrations creates the database, in SQLite and in PostgreSQL.
//
// Nobody has an installation yet, so a table changes where it is created. After the first
// release a change is a new migration, at the end of the list.
package migrations

import (
	"context"
	"fmt"

	"go.laravel.com/cache"
	"go.laravel.com/db"
	"go.laravel.com/queue"
	"go.laravel.com/schema"
	"go.laravel.com/workflow"
)

var All = []db.Migration{
	{Name: "2026_12_25_000001_create_cache_tables", Run: cache.CreateTables},
	{Name: "2026_12_25_000002_create_queue_tables", Run: queue.CreateTables},
	{Name: "2026_12_25_000003_create_account_tables", Run: accountTables},
	{Name: "2026_12_25_000004_create_directory_tables", Run: directoryTables},
	{Name: "2026_12_25_000005_create_source_tables", Run: sourceTables},
	{Name: "2026_12_25_000006_create_access_tables", Run: accessTables},
	{Name: "2026_12_25_000007_create_content_tables", Run: contentTables},
	{Name: "2026_12_25_000008_create_sharing_tables", Run: sharingTables},
	{Name: "2026_12_25_000009_create_delivery_tables", Run: deliveryTables},
	{Name: "2026_12_25_000010_create_assistant_tables", Run: assistantTables},
	{Name: "2026_12_25_000011_create_history_tables", Run: historyTables},
	{Name: "2026_12_26_000001_create_workflow_tables", Run: workflow.CreateTables},
	{Name: "2026_12_26_000002_create_lake_tables", Run: lakeTables},
	{Name: "2026_12_26_000003_create_connector_tables", Run: connectorTables},
	{Name: "2026_12_26_000004_create_transform_tables", Run: transformTables},
	{Name: "2026_12_26_000005_create_writing_tables", Run: writingTables},
	{Name: "2026_12_26_000006_create_post_tables", Run: postTables},
	{Name: "2026_12_26_000007_create_data_test_tables", Run: testTables},
	{Name: "2026_12_26_000008_create_own_code_table", Run: ownCodeTables},
	{Name: "2026_12_26_000009_create_space_tables", Run: spaceTables},
	{Name: "2026_12_26_000010_create_transform_plan_tables", Run: transformPlanTables},
}

type table struct {
	name   string
	define func(*schema.Blueprint)
}

func create(ctx context.Context, tables ...table) error {
	for _, table := range tables {
		if err := schema.Create(ctx, table.name, table.define); err != nil {
			return fmt.Errorf("%s: %w", table.name, err)
		}
	}

	return nil
}
