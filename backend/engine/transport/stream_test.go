package transport

import (
	"errors"
	"runtime"
	"testing"
	"time"
)

// numbers gives the numbers from 1 to 200000, and a text that would take 100 MB.
var numbers = map[string]string{
	ClickHouse: "SELECT toInt64(number + 1) AS n, repeat('x', 500) AS t FROM numbers(200000)",
	Postgres:   "SELECT n, repeat('x', 500) AS t FROM generate_series(1, 200000) AS n",
	SQLite:     "WITH RECURSIVE s(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM s WHERE n < 200000) SELECT n, printf('%.500c', 'x') AS t FROM s",
	Spark:      "SELECT id + 1 AS n, repeat('x', 500) AS t FROM range(200000) ORDER BY 1",
	Trino:      "SELECT (a - 1) * 10000 + b AS n, lpad('x', 500, 'x') AS t FROM UNNEST(sequence(1, 20)) x (a) CROSS JOIN UNNEST(sequence(1, 10000)) y (b) ORDER BY 1",
	Vertica:    "SELECT n, repeat('x', 500) AS t FROM (SELECT row_number() OVER () AS n FROM system_columns a CROSS JOIN system_columns b) z WHERE n <= 200000 ORDER BY 1",
	MySQL: "WITH d AS (SELECT 0 AS n UNION ALL SELECT 1 UNION ALL SELECT 2 UNION ALL SELECT 3 UNION ALL SELECT 4 UNION ALL SELECT 5" +
		" UNION ALL SELECT 6 UNION ALL SELECT 7 UNION ALL SELECT 8 UNION ALL SELECT 9)" +
		" SELECT 1 + a.n + 10 * b.n + 100 * c.n + 1000 * e.n + 10000 * f.n + 100000 * g.n AS n, repeat('x', 500) AS t" +
		" FROM d a, d b, d c, d e, d f, d g WHERE g.n < 2 ORDER BY n",
}

func TestAStreamKeepsNoRow(t *testing.T) {
	each(t, func(t *testing.T, source Source) {
		query := numbers[source.Engine]
		if query == "" {
			t.Skip("no numbers are written for it")
		}
		settings := quick
		settings.Statement, settings.Answer = 30*time.Second, 1<<20 // of each row
		pools := open(t, settings)

		var before, during runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)
		var last int64
		result, err := pools.Stream(t.Context(), source, query, nil, func(columns []Column, row []any) error {
			if n, _ := row[0].(int64); n != last+1 || len(columns) != 2 || len(row[1].(string)) != 500 {
				t.Fatalf("after %d came %v, with the columns %v", last, row, columns)
			}
			if last++; last == 190_000 {
				runtime.GC()
				runtime.ReadMemStats(&during)
			}

			return nil
		})
		if err != nil || last != 200_000 || len(result.Rows) != 0 || len(result.Columns) != 2 {
			t.Fatalf("%d rows and %v (%v)", last, result, err)
		}
		if grown := int64(during.HeapAlloc) - int64(before.HeapAlloc); grown > 20<<20 {
			t.Errorf("%d MB are in memory near the end", grown>>20)
		}
	})
}

func TestAStreamEndsWithWhoeverReadsIt(t *testing.T) {
	enough := errors.New("enough")
	each(t, func(t *testing.T, source Source) {
		query := numbers[source.Engine]
		if query == "" {
			t.Skip("no numbers are written for it")
		}
		settings := quick
		settings.Open = 1
		pools := open(t, settings)
		for range 3 {
			read := 0
			_, err := pools.Stream(t.Context(), source, query, nil, func([]Column, []any) error {
				if read++; read == 10 {
					return enough
				}

				return nil
			})
			if err != enough || read != 10 {
				t.Fatalf("%d rows, and the error was %v", read, err)
			}
		}
		if result := run(t, pools, source, one(source.Engine)); len(result.Rows) != 1 {
			t.Error("the connection was not free after it")
		}
	})
}

func TestAStreamNeverGivesARowTwice(t *testing.T) {
	to := &sink{row: func([]Column, []any) error { return nil }}
	first, again := &Result{to: to}, &Result{to: to}
	if err := errors.Join(first.add([]any{1}, 0), first.add([]any{2}, 0)); err != nil {
		t.Fatal(err)
	}
	if err := again.add([]any{1}, 0); !errors.Is(err, errInterrupted) || !gaveUp(err) {
		t.Errorf("a query that was sent again gave %v", err)
	}
}
