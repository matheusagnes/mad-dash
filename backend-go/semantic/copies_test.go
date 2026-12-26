package semantic_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The copies of a source have the rows of everybody. Nothing reads them once it has rules
// about its rows, but they would still be in a file of this server until the next sweep,
// and the models would still say how many rows there are.
func TestWhoeverTurnsTheRulesOnForgetsTheCopies(t *testing.T) {
	err := filepath.WalkDir("..", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() && slices.Contains([]string{"tests", "migrations", ".agents"}, entry.Name()) {
			return filepath.SkipDir
		}
		if entry.IsDir() || filepath.Ext(path) != ".go" || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		positions := token.NewFileSet()
		file, err := parser.ParseFile(positions, path, nil, 0)
		if err != nil {
			return err
		}
		for _, at := range careless(file) {
			t.Errorf("%s changes row_security_enabled without semantic.ForgetCopies in the same function", positions.Position(at))
		}

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestTheInspectionFindsWhoKeepsTheCopies(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "x.go", `package x

func column() { model.Update(ctx, source, db.Values{"row_security_enabled": true}) }

func field() { source.RowSecurityEnabled = true }

func fine() {
	model.Update(ctx, source, db.Values{"row_security_enabled": true})
	semantic.ForgetCopies(ctx, source)
}

func reads() bool { return query.WhereEq("row_security_enabled", false) && source.RowSecurityEnabled }
`, 0)
	if err != nil {
		t.Fatal(err)
	}
	if found := careless(file); len(found) != 2 {
		t.Errorf("found %d of 2", len(found))
	}
}

// careless are the places that change the column in a function that leaves the copies.
func careless(file *ast.File) []token.Pos {
	var all []token.Pos
	for _, declaration := range file.Decls {
		function, ok := declaration.(*ast.FuncDecl)
		if !ok {
			continue
		}
		var changes []token.Pos
		forgets := false
		ast.Inspect(function, func(node ast.Node) bool {
			switch node := node.(type) {
			case *ast.Ident:
				forgets = forgets || node.Name == "ForgetCopies"
			case *ast.KeyValueExpr:
				if key, ok := node.Key.(*ast.BasicLit); ok && key.Value == `"row_security_enabled"` {
					changes = append(changes, node.Pos())
				}
			case *ast.AssignStmt:
				for _, to := range node.Lhs {
					if field, ok := to.(*ast.SelectorExpr); ok && field.Sel.Name == "RowSecurityEnabled" {
						changes = append(changes, node.Pos())
					}
				}
			}

			return true
		})
		if !forgets {
			all = append(all, changes...)
		}
	}

	return all
}
