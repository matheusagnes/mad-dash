package migrations

import (
	"go.laravel.com/cache"
	"go.laravel.com/db"
	"go.laravel.com/queue"
)

// own holds the migrations PHP does not have.
var own = []db.Migration{
	// The cache table of PHP keeps the expiration as a number, and this framework as a
	// moment. The names of the tables are in bootstrap/environment.go.
	{Name: "2026_12_25_000001_create_go_cache_tables", Run: cache.CreateTables},
	// The jobs of PHP name PHP classes, and its tables have other columns.
	{Name: "2026_12_25_000002_create_go_queue_tables", Run: queue.CreateTables},
}
