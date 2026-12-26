package sqlgen_test

import (
	"testing"

	"app/engine/model"
	"app/engine/sqlgen"
)

// The tests have no server of these: this SQL was checked by reading it, and never run.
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

func TestStatisticsInTheCloud(t *testing.T) {
	m, err := sqlgen.Prepare(model.Definition{
		Primary: "o", Tables: []model.Table{{Alias: "o", Name: "orders"}},
		Fields: []model.Field{{Name: "total", Type: model.Number, Table: "o", Column: "total"}},
		Metrics: []model.Metric{
			{Name: "p90", Agg: model.Percentile, Percentile: 90, Field: "total"}, {Name: "deviation", Agg: model.StdDev, Field: "total"},
			{Name: "variance", Agg: model.Variance, Field: "total"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	for engine, want := range map[string]string{
		sqlgen.SQLServer: `select top 11 sum(case when abs([__md_fan].[p0] - (1 + 0.9 * ([__md_fan].[n0] - 1))) < 1 then [__md_fan].[e0] * (1 - abs([__md_fan].[p0] - (1 + 0.9 * ([__md_fan].[n0] - 1)))) end) as [m0], stdev([__md_fan].[e1]) as [m1], var([__md_fan].[e2]) as [m2] from (select [__md_fan].[e0] as [e0], row_number() over (order by case when [__md_fan].[e0] is null then 1 else 0 end, [__md_fan].[e0]) as [p0], count([__md_fan].[e0]) over () as [n0], [__md_fan].[e1] as [e1], [__md_fan].[e2] as [e2] from (select [o].[total] as [e0], [o].[total] as [e1], [o].[total] as [e2] from [orders] as [o]) as [__md_fan]) as [__md_fan]`,
		sqlgen.BigQuery:  "select sum(case when abs(`__md_fan`.`p0` - (1 + 0.9 * (`__md_fan`.`n0` - 1))) < 1 then `__md_fan`.`e0` * (1 - abs(`__md_fan`.`p0` - (1 + 0.9 * (`__md_fan`.`n0` - 1)))) end) as `m0`, stddev_samp(`__md_fan`.`e1`) as `m1`, var_samp(`__md_fan`.`e2`) as `m2` from (select `__md_fan`.`e0` as `e0`, row_number() over (order by case when `__md_fan`.`e0` is null then 1 else 0 end, `__md_fan`.`e0`) as `p0`, count(`__md_fan`.`e0`) over () as `n0`, `__md_fan`.`e1` as `e1`, `__md_fan`.`e2` as `e2` from (select `o`.`total` as `e0`, `o`.`total` as `e1`, `o`.`total` as `e2` from `orders` as `o`) as `__md_fan`) as `__md_fan` limit 11",
		sqlgen.Snowflake: `select percentile_cont(0.9) within group (order by "o"."total") as "m0", stddev_samp("o"."total") as "m1", var_samp("o"."total") as "m2" from "orders" as "o" limit 11`,
	} {
		query, err := asked(t, m, `{"metrics":["p90","deviation","variance"]}`, sqlgen.Options{MaxRows: 10, Rows: sqlgen.EveryRow})(engine)
		if err != nil {
			t.Fatal(err)
		}
		if query.SQL != want {
			t.Errorf("%s:\ngot  %s\nwant %s", engine, query.SQL, want)
		}
	}
}
