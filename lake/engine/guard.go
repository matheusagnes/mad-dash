package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Catalog is the name that the published tables are attached with.
const Catalog = "lake"

// Refused says why a statement was not run. Its words are for the person who wrote it.
type Refused struct{ Reason string }

func (r *Refused) Error() string { return r.Reason }

func refuse(format string, args ...any) error {
	return &Refused{fmt.Sprintf(format, args...)}
}

// tables has the columns of each published table. All the names are folded.
type tables map[string][]string

// check reads a statement as DuckDB itself understood it, and refuses everything that is not
// in the lists of names.go. The locks of the reader are not enough without it: inside the
// folder that it may read, DuckDB can also write a file, attach a database, read the tables
// of the catalog and go back to a version with rows that were deleted.
func check(ctx context.Context, conn *sql.Conn, statement string, published tables) error {
	var tree string
	if err := conn.QueryRowContext(ctx, "SELECT json_serialize_sql($1::VARCHAR)::VARCHAR", statement).Scan(&tree); err != nil {
		return err
	}

	return checkTree(tree, published)
}

func checkTree(tree string, published tables) error {
	decoder := json.NewDecoder(strings.NewReader(tree))
	decoder.UseNumber()
	var root map[string]any
	if err := decoder.Decode(&root); err != nil {
		return err
	}
	if root["error"] != false {
		return refuse("Only a query that reads is allowed: %v", root["error_message"])
	}
	if statements, _ := root["statements"].([]any); len(statements) != 1 {
		return refuse("Write one statement.")
	}
	g := guard{published: published}
	if err := g.walk(root, nil); err != nil {
		return err
	}

	return g.checkFileColumns()
}

type guard struct {
	published tables
	read      []string
	// Columns that DuckDB adds to every file that it reads.
	fileColumns []string
}

// walk goes through every value, so nothing is left out because of where it is. ctes are the
// names that a WITH gives at this point.
func (g *guard) walk(value any, ctes []string) error {
	switch value := value.(type) {
	case []any:
		for _, one := range value {
			if err := g.walk(one, ctes); err != nil {
				return err
			}
		}
	case map[string]any:
		return g.node(value, ctes)
	}

	return nil
}

func (g *guard) node(node map[string]any, ctes []string) error {
	for name := range node {
		if !fields[name] {
			return refuse("This query uses something that is not allowed here (%s).", name)
		}
	}
	kind, isNode := node["type"].(string)
	if isNode && !nodes[kind] {
		return refuse("This query uses something that is not allowed here (%s).", kind)
	}
	if with, ok := node["cte_map"]; ok {
		var err error
		if ctes, err = g.with(with, ctes); err != nil {
			return err
		}
	}

	// These have to be read together with what is around them.
	skipped := []string{"cte_map"}
	var err error
	switch kind {
	case "BASE_TABLE":
		err = g.table(node, ctes)
	case "COLUMN_REF":
		g.column(node)
	case "TYPE":
		err = named(node, "type_name", types, "The type")
	case "TABLE_FUNCTION":
		skipped = append(skipped, "function")
		err = g.tableFunction(node, ctes)
	case "RECURSIVE_CTE_NODE":
		skipped = append(skipped, "left")
		// Only the second half may read what the query itself has found so far.
		if err = g.walk(node["left"], ctes); err == nil {
			ctes = append(slices.Clone(ctes), text(node, "cte_name"))
		}
	default:
		if _, ok := node["function_name"]; ok {
			err = named(node, "function_name", functions, "The function")
		}
	}
	if err != nil {
		return err
	}
	for name, inner := range node {
		if slices.Contains(skipped, name) {
			continue
		}
		if err := g.walk(inner, ctes); err != nil {
			return err
		}
	}

	return nil
}

// with adds the names of a WITH. Each of its queries reads the ones before it.
func (g *guard) with(node any, ctes []string) ([]string, error) {
	object, _ := node.(map[string]any)
	entries, _ := object["map"].([]any)
	ctes = slices.Clone(ctes)
	for _, entry := range entries {
		entry, _ := entry.(map[string]any)
		if err := g.walk(entry, ctes); err != nil {
			return nil, err
		}
		ctes = append(ctes, text(entry, "key"))
	}

	return ctes, nil
}

// table is one that was published, or one that the query itself made. Any other name could be
// a file, a view of the system or a table of the catalog.
func (g *guard) table(node map[string]any, ctes []string) error {
	catalog, schema, name := text(node, "catalog_name"), text(node, "schema_name"), text(node, "table_name")
	if err := samePath(node, catalog, schema, name); err != nil {
		return err
	}
	if node["at_clause"] != nil {
		return refuse("A query reads the current version of a table.")
	}
	if catalog == "" && schema == "" && slices.Contains(ctes, name) {
		return nil
	}
	isOurs := (catalog == "" || catalog == Catalog) && (schema == "" || schema == "main") ||
		catalog == "" && schema == Catalog
	if _, ok := g.published[name]; !ok || !isOurs {
		return refuse("There is no published table %q.", name)
	}
	g.read = append(g.read, name)

	return nil
}

func (g *guard) column(node map[string]any) {
	path, _ := node["column_names"].([]any)
	for _, part := range path {
		if name, _ := part.(string); fileColumns[fold(name)] {
			g.fileColumns = append(g.fileColumns, fold(name))
		}
	}
}

// checkFileColumns refuses the name of the file that a row is in, which shows how the folders
// of the server are. A table may have a column with that name, and then it is the one read.
func (g *guard) checkFileColumns() error {
	for _, column := range g.fileColumns {
		for _, table := range g.read {
			if !slices.Contains(g.published[table], column) {
				return refuse("The table %q has no column %q.", table, column)
			}
		}
	}

	return nil
}

func (g *guard) tableFunction(node map[string]any, ctes []string) error {
	function, _ := node["function"].(map[string]any)
	if err := named(function, "function_name", tableFunctions, "The function"); err != nil {
		return err
	}
	inside := maps.Clone(function)
	delete(inside, "function_name")

	return g.walk(inside, ctes)
}

// named accepts what is in a list and is not of another catalog or schema.
func named(node map[string]any, key string, allowed map[string]bool, what string) error {
	name := text(node, key)
	if !allowed[name] {
		return refuse("%s %q is not allowed here.", what, name)
	}
	if text(node, "catalog") != "" || text(node, "schema") != "" {
		return refuse("%s %q is not allowed here with a schema.", what, name)
	}

	return samePath(node, name)
}

// samePath fails if the two ways in which the tree writes a name do not agree.
func samePath(node map[string]any, names ...string) error {
	qualified, ok := node["qualified_name"].(map[string]any)
	if !ok {
		return nil
	}
	path, _ := qualified["path"].([]any)
	written := make([]string, len(path))
	for i, part := range path {
		name, _ := part.(string)
		written[i] = fold(name)
	}
	names = slices.DeleteFunc(names, func(name string) bool { return name == "" })
	if !slices.Equal(names, written) {
		return refuse("The name %q cannot be read.", strings.Join(written, "."))
	}

	return nil
}

func text(node map[string]any, key string) string {
	value, _ := node[key].(string)

	return fold(value)
}

// fold is how DuckDB compares names. The lower case of Unicode would take two different names
// for the same one.
func fold(name string) string {
	return strings.Map(func(r rune) rune {
		if 'A' <= r && r <= 'Z' {
			return r + 'a' - 'A'
		}

		return r
	}, name)
}
