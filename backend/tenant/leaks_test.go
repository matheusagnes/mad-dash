package tenant

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// The compiler cannot tell a query that forgot its organization, and one of those shows
// a client the data of another. So the source is read here.
func TestNoQueryForgetsTheOrganization(t *testing.T) {
	tables := ownedTables(t, "../database/migrations")
	if len(tables) < 30 || !tables["dashboards"] || tables["users"] {
		t.Fatalf("the tables with an organization were not recognized: %v", tables)
	}
	problems := inspect(t, "..", tables, ownedModels(t, "../models"))
	for _, problem := range problems {
		t.Error(problem)
	}
}

func TestTheInspectionFindsAForgottenOrganization(t *testing.T) {
	directory := t.TempDir()
	source := `package leaks

func leak(r *web.Request) {
	model.Query[models.AccessGroup]().Get(r)
	model.Find[models.AccessGroup](r, 1)
	db.Table("access_groups").Get(r)
	db.Select[row](r, "SELECT * FROM access_groups")
	tenant.Unscoped[models.AccessGroup]("")
}

func fine(r *web.Request) {
	tenant.Query[models.AccessGroup](r).Get(r)
	model.Query[models.User]().Get(r)
	db.Table("users").Get(r)
	db.Table("access_groups").WhereEq("organization_id", 1).Get(r)
}

func checked(r *web.Request) {
	tenant.Slug(r, "access_groups", "name", "group")
	data.Get("access_groups")
}
`
	if err := os.WriteFile(filepath.Join(directory, "leaks.go"), []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	problems := inspect(t, directory, map[string]bool{"access_groups": true}, map[string]bool{"AccessGroup": true})
	if len(problems) != 5 {
		t.Errorf("found %d of 5:\n%s", len(problems), strings.Join(problems, "\n"))
	}
	if !ownedModels(t, "../models")["AccessGroup"] || ownedModels(t, "../models")["User"] {
		t.Error("the models with an organization were not recognized")
	}
}

// ownedTables are the ones that the migrations create with an organization.
func ownedTables(t *testing.T, directory string) map[string]bool {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(directory, "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	owned := map[string]bool{}
	for _, path := range files {
		source, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, definition := range strings.Split(string(source), "\t\ttable{\"")[1:] {
			name, columns, _ := strings.Cut(definition, `"`)
			owned[name] = strings.Contains(columns, `("organization_id")`)
		}
	}

	return owned
}

func ownedModels(t *testing.T, directory string) map[string]bool {
	t.Helper()
	owned := map[string]bool{}
	each(t, directory, func(file *ast.File, _ *token.FileSet) {
		ast.Inspect(file, func(node ast.Node) bool {
			spec, ok := node.(*ast.TypeSpec)
			if !ok {
				return true
			}
			if structure, ok := spec.Type.(*ast.StructType); ok {
				for _, field := range structure.Fields.List {
					if slices.ContainsFunc(field.Names, func(name *ast.Ident) bool { return name.Name == "OrganizationID" }) {
						owned[spec.Name.Name] = true
					}
				}
			}

			return true
		})
	})

	return owned
}

func inspect(t *testing.T, directory string, tables, models map[string]bool) []string {
	t.Helper()
	var problems []string
	each(t, directory, func(file *ast.File, positions *token.FileSet) {
		report := func(node ast.Node, problem string) {
			problems = append(problems, positions.Position(node.Pos()).String()+": "+problem)
		}
		for _, declaration := range file.Decls {
			function, ok := declaration.(*ast.FuncDecl)
			if !ok || function.Body == nil || function.Name.Name == "TableName" {
				continue
			}
			names := false
			// Names given to this package, which adds the organization, fields of a request, and folders.
			through := map[ast.Node]bool{}
			ast.Inspect(function.Body, func(node ast.Node) bool {
				if value, ok := text(node); ok && strings.Contains(value, "organization_id") {
					names = true
				}
				if pair, ok := node.(*ast.KeyValueExpr); ok {
					through[pair.Key] = true // never a table
				}
				call, ok := node.(*ast.CallExpr)
				if !ok {
					return true
				}
				if to, _, _ := strings.Cut(selector(call.Fun), "."); slices.Contains([]string{"tenant", "input", "data", "refuse", "kept"}, to) {
					for _, argument := range call.Args {
						through[argument] = true
					}
				}

				return true
			})
			ast.Inspect(function.Body, func(node ast.Node) bool {
				if value, ok := text(node); ok && !names && !through[node] && mentions(value, tables) {
					report(node, "reads "+value+" without organization_id")
				}
				call, ok := node.(*ast.CallExpr)
				if !ok {
					return true
				}
				generic, ok := call.Fun.(*ast.IndexExpr)
				if !ok {
					return true
				}
				function, model := selector(generic.X), selector(generic.Index)
				if name, ok := strings.CutPrefix(model, "models."); ok && models[name] {
					if strings.HasPrefix(function, "model.") && function != "model.Related" {
						report(call, function+" ignores the organization of "+name+": use tenant.Query")
					}
					if function == "tenant.Unscoped" && len(call.Args) == 1 {
						if reason, _ := text(call.Args[0]); reason == "" {
							report(call, "tenant.Unscoped needs a reason")
						}
					}
				}

				return true
			})
		}
	})

	return problems
}

func each(t *testing.T, directory string, visit func(*ast.File, *token.FileSet)) {
	t.Helper()
	err := filepath.WalkDir(directory, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		// What is in engine cannot reach the database of the application.
		if entry.IsDir() && slices.Contains([]string{"tests", "migrations", "engine", ".agents"}, entry.Name()) {
			return filepath.SkipDir
		}
		if entry.IsDir() || filepath.Ext(path) != ".go" || strings.HasSuffix(path, "_test.go") ||
			strings.HasSuffix(path, "seeders/sales.go") { // it fills a database of a shop, which has customers of its own
			return nil
		}
		positions := token.NewFileSet()
		file, err := parser.ParseFile(positions, path, nil, 0)
		if err != nil {
			return err
		}
		visit(file, positions)

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func mentions(value string, tables map[string]bool) bool {
	if tables[value] {
		return true
	}
	for _, match := range regexp.MustCompile(`(?i)\b(?:from|join|into|update)\s+"?(\w+)`).FindAllStringSubmatch(value, -1) {
		if tables[match[1]] {
			return true
		}
	}

	return false
}

func text(node ast.Node) (string, bool) {
	literal, ok := node.(*ast.BasicLit)
	if !ok || literal.Kind != token.STRING {
		return "", false
	}
	value, err := strconv.Unquote(literal.Value)

	return value, err == nil
}

func selector(expression ast.Expr) string {
	if s, ok := expression.(*ast.SelectorExpr); ok {
		if x, ok := s.X.(*ast.Ident); ok {
			return x.Name + "." + s.Sel.Name
		}
	}
	if x, ok := expression.(*ast.Ident); ok {
		return x.Name
	}

	return ""
}
