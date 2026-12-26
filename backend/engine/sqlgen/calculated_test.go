package sqlgen_test

import (
	"testing"

	"app/engine/model"
	"app/engine/sqlgen"
)

// The tests have no server of these, so this is the SQL that was read by a person.
func TestAMetricMadeOfOthersInTheCloud(t *testing.T) {
	m, err := sqlgen.Prepare(model.Definition{
		Primary: "o", Tables: []model.Table{{Alias: "o", Name: "orders"}},
		Fields: []model.Field{
			{Name: "country", Type: model.String, Table: "o", Column: "country"}, {Name: "total", Type: model.Number, Table: "o", Column: "total"},
		},
		Metrics: []model.Metric{
			{Name: "revenue", Agg: model.Sum, Field: "total"}, {Name: "orders", Agg: model.Count, Field: "*"},
			{Name: "ticket", Expression: "revenue / orders"}, {Name: "share", Expression: "revenue / total(revenue)"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	for engine, want := range map[string]string{
		sqlgen.SQLServer: `select top 11 [o].[country] as [d0], case when count_big(*) = 0 then null else (cast(sum([o].[total] + cast(0 as bigint)) as float) / count_big(*)) end as [m0], case when max([__md_total].[t0]) = 0 then null else (cast(sum([o].[total] + cast(0 as bigint)) as float) / max([__md_total].[t0])) end as [m1] from [orders] as [o] cross join (select sum([o].[total] + cast(0 as bigint)) as [t0] from [orders] as [o]) as [__md_total] group by [o].[country] having (case when count_big(*) = 0 then null else (cast(sum([o].[total] + cast(0 as bigint)) as float) / count_big(*)) end > ?)`,
		sqlgen.BigQuery:  "select `o`.`country` as `d0`, safe_divide(cast(sum(`o`.`total`) as float64), count(*)) as `m0`, safe_divide(cast(sum(`o`.`total`) as float64), max(`__md_total`.`t0`)) as `m1` from `orders` as `o` cross join (select sum(`o`.`total`) as `t0` from `orders` as `o`) as `__md_total` group by `o`.`country` having (safe_divide(cast(sum(`o`.`total`) as float64), count(*)) > ?) limit 11",
		sqlgen.Snowflake: `select "o"."country" as "d0", case when count(*) = 0 then null else (cast(sum("o"."total") as double) / count(*)) end as "m0", case when max("__md_total"."t0") = 0 then null else (cast(sum("o"."total") as double) / max("__md_total"."t0")) end as "m1" from "orders" as "o" cross join (select sum("o"."total") as "t0" from "orders" as "o") as "__md_total" group by "o"."country" having (case when count(*) = 0 then null else (cast(sum("o"."total") as double) / count(*)) end > ?) limit 11`,
	} {
		query, err := asked(t, m, `{"dimensions":["country"],"metrics":["ticket","share"],"filters":[{"field":"ticket","op":">","value":10}]}`,
			sqlgen.Options{MaxRows: 10, Rows: sqlgen.EveryRow})(engine)
		if err != nil {
			t.Fatal(err)
		}
		if query.SQL != want {
			t.Errorf("%s:\ngot  %s\nwant %s", engine, query.SQL, want)
		}
	}
}
