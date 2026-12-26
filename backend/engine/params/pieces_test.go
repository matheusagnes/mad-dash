package params

import (
	"errors"
	"testing"

	"app/engine/failure"
)

func TestOptionalPieces(t *testing.T) {
	given := func(name string) bool { return name == "a" || name == "b" }
	for _, c := range []struct {
		name, engine, sql, want string
	}{
		{"with a value", "pgsql", "select 1 [[where x = :a]]", "select 1  where x = :a "},
		{"without one", "pgsql", "select 1 [[where x = :no]]", "select 1  "},
		{"with one of two", "pgsql", "select 1 [[where x = :a and y = :no]]", "select 1  "},
		{"each on its own", "pgsql", "select 1 where 1=1 [[and x = :a]] [[and y = :no]][[and z = :b]]", "select 1 where 1=1  and x = :a    and z = :b "},
		{"an array of arrays", "pgsql", "select ARRAY[[1, 2], [3, 4]] [[where x = :no]]", "select ARRAY[[1, 2], [3, 4]]  "},
		{"an array at the end", "pgsql", "select 1 [[where x = ARRAY[:a]]]", "select 1  where x = ARRAY[:a] "},
		{"a cast is no name", "pgsql", "select ARRAY[[1::int]]", "select ARRAY[[1::int]]"},
		{"in a text", "pgsql", "select '[[ :no ]]' [[, ']]' || :a]]", "select '[[ :no ]]'  , ']]' || :a "},
		{"in a comment", "pgsql", "select 1 -- [[ :no ]]\n[[, :a]]", "select 1 -- [[ :no ]]\n , :a "},
		{"quoted names", "sqlsrv", "select [a] from [t] [[where [b] = :no]]", "select [a] from [t]  "},
		{"quoted names that stay", "sqlsrv", "select [a] from [t] [[where [b] = :a]]", "select [a] from [t]  where [b] = :a "},
		{"next to words", "mysql", "select 1[[+:a]]from t", "select 1 +:a from t"},
	} {
		got, err := Pieces(c.sql, c.engine, given)
		if err != nil || got != c.want {
			t.Errorf("%s: got %q, %v\nwant %q", c.name, got, err, c.want)
		}
	}
	for name, sql := range map[string]string{
		"inside another": "select 1 [[where x = :a [[and y = :b]] ]]",
		"without an end": "select 1 [[where x = :a",
	} {
		_, err := Pieces(sql, "pgsql", given)
		if refused, ok := errors.AsType[*failure.Error](err); !ok || refused.Code != failure.SQLForbidden {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestAListAndAConditionInPlaceOfAName(t *testing.T) {
	sql, args, err := Bind("select 1 where :day and x in (:xs) and y = :y", "pgsql", map[string]any{
		"day": Condition{SQL: "(d >= ? and d < ?)", Args: []any{"1", "2"}}, "xs": []any{"a", ":y", "?"}, "y": "]]",
	})
	if err != nil {
		t.Fatal(err)
	}
	equal(t, sql, []any{sql, args}, []any{"select 1 where (d >= ? and d < ?) and x in (?, ?, ?) and y = ?", []any{"1", "2", "a", ":y", "?", "]]"}})
}
