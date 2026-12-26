package sqlgen_test

import (
	"os"
	"strings"
	"testing"
	"time"

	"app/engine/model"
	"app/engine/sqlgen"
	"app/engine/transport"
)

// The other tests of the clouds talk to servers that repeat recorded answers. This one takes
// a real account, asks a question without tables, and is skipped without its variables.
func TestARealCloud(t *testing.T) {
	account := func(name string) string { return os.Getenv("MD_TEST_" + name) }
	for name, cloud := range map[string]struct {
		file   string // with the key
		day    string // the name of a column, as a person writes it
		source transport.Source
	}{
		"BigQuery": {account("BIGQUERY_CREDENTIALS"), "day", transport.Source{
			Engine: sqlgen.BigQuery, Database: account("BIGQUERY_DATASET"),
			Project: account("BIGQUERY_PROJECT"), Location: account("BIGQUERY_LOCATION"), MaxBytes: 10 << 20,
		}},
		"Snowflake": {account("SNOWFLAKE_KEY"), `"day"`, transport.Source{
			Engine: sqlgen.Snowflake, Host: account("SNOWFLAKE_ACCOUNT"), Username: account("SNOWFLAKE_USER"),
			Password: account("SNOWFLAKE_PASSPHRASE"), Database: account("SNOWFLAKE_DATABASE"),
			Schema: account("SNOWFLAKE_SCHEMA"), Warehouse: account("SNOWFLAKE_WAREHOUSE"), Role: account("SNOWFLAKE_ROLE"),
		}},
	} {
		t.Run(name, func(t *testing.T) {
			// A Sunday is in the week of the Monday before.
			m, err := sqlgen.Prepare(model.Definition{
				Base: "sql", SQL: "select cast('2025-01-19' as date) as " + cloud.day,
				Fields:  []model.Field{{Name: "day", Type: model.Date, Column: "day"}},
				Metrics: []model.Metric{{Name: "days", Agg: model.Count, Field: "day"}},
			})
			if err != nil {
				t.Fatal(err)
			}
			query, err := asked(t, m, `{"dimensions":[{"field":"day","bucket":"week"}],"metrics":["days"],
				"filters":[{"field":"day","op":">=","value":"2025-01-01"}]}`, sqlgen.Options{MaxRows: 10, Rows: sqlgen.EveryRow})(cloud.source.Engine)
			if err != nil {
				t.Fatal(err)
			}
			if cloud.file == "" {
				t.Skip("needs MD_TEST_" + strings.ToUpper(name) + "_*, in docs/connectors.md")
			}
			key, err := os.ReadFile(cloud.file)
			if err != nil {
				t.Fatal(err)
			}
			source := cloud.source
			source.Credentials, source.ReadOnly = string(key), true
			pools := transport.NewPools(transport.Settings{Connect: 10 * time.Second, Statement: time.Minute, Open: 1, Idle: time.Minute})
			t.Cleanup(pools.Close)
			result, err := pools.Run(t.Context(), source, query.SQL, query.Args...)
			if err != nil {
				t.Fatalf("%v\n%s", err, query.SQL)
			}
			if got := answer(query.Columns, result.Rows, true); got != "\n2025-01-13 | 1" {
				t.Errorf("got %s\n%s", got, query.SQL)
			}
		})
	}
}
