package openapi_test

import (
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/tools/go/packages"
)

// source is what the handlers say of themselves: the fields that they read, with their rules,
// and the types that they answer with.
type source struct {
	functions map[string]*function // by types.Func.FullName
	variables map[string]variable  // of packages, by path and name
}

// variable is what one begins with.
type variable struct {
	value ast.Expr
	info  *types.Info
}

type function struct {
	declaration *ast.FuncDecl
	info        *types.Info
}

func load(t *testing.T) *source {
	t.Helper()
	found, err := packages.Load(&packages.Config{
		Dir: "../..",
		// Without NeedDeps, what is not of the application comes compiled, which is much faster.
		Mode: packages.NeedName | packages.NeedFiles | packages.NeedCompiledGoFiles | packages.NeedImports |
			packages.NeedTypes | packages.NeedTypesSizes | packages.NeedSyntax | packages.NeedTypesInfo | packages.NeedExportFile,
	}, "app/...")
	if err != nil {
		t.Fatal(err)
	}
	s := &source{map[string]*function{}, map[string]variable{}}
	for _, p := range found {
		for _, problem := range p.Errors {
			t.Fatal(problem)
		}
		for _, file := range p.Syntax {
			for _, declaration := range file.Decls {
				switch d := declaration.(type) {
				case *ast.FuncDecl:
					if object, ok := p.TypesInfo.Defs[d.Name].(*types.Func); ok && d.Body != nil {
						s.functions[object.FullName()] = &function{d, p.TypesInfo}
					}
				case *ast.GenDecl:
					s.keep(d, p)
				}
			}
		}
	}

	return s
}

func (s *source) keep(d *ast.GenDecl, p *packages.Package) {
	if d.Tok != token.VAR {
		return
	}
	for _, spec := range d.Specs {
		value := spec.(*ast.ValueSpec)
		if len(value.Names) != len(value.Values) {
			continue
		}
		for i, name := range value.Names {
			s.variables[p.PkgPath+"."+name.Name] = variable{value.Values[i], p.TypesInfo}
		}
	}
}

// field is one input.F.
type field struct {
	name  string
	rules []rule
}

type rule struct {
	name       string
	parameters []string
	// open is for a rule whose values are only known while the server runs.
	open bool
}

func (f *field) rule(name string) *rule {
	i := slices.IndexFunc(f.rules, func(r rule) bool { return r.name == name })
	if i < 0 {
		return nil
	}

	return &f.rules[i]
}

type answer struct {
	data, meta types.Type // nil without one
	page       bool
	status     int
	file       bool
}

type operation struct {
	comment  string
	fields   []field
	queries  []string // read from the address without a rule
	integers []string // parts of the path that are numbers
	answers  []answer
	dynamic  []string // what this could not read, for the message of a failure
}

// operation follows a handler through every function of the application that it calls and that
// is about requests: the ones of handlers and of content.
func (s *source) operation(handler string) *operation {
	// Some handlers are made by a function: versions.Index(kind) is versions.Index.func1.
	name, _, _ := strings.Cut(handler, ".func")
	found := s.functions[name]
	if found == nil {
		return nil
	}
	o := &operation{comment: found.declaration.Doc.Text()}
	w := &walk{source: s, into: o, seen: map[*function]bool{}}
	w.visit(found)
	// What answers through a function that somebody gave it has the status of that one.
	if len(w.given) == 0 {
		w.given = []int{http.StatusOK}
	}
	for _, late := range w.late {
		late.status = w.given[0]
		o.answers = append(o.answers, late)
	}

	return o
}

type walk struct {
	source *source
	into   *operation
	seen   map[*function]bool
	given  []int    // the status of each api.OK and api.Created given as a value
	late   []answer // through a function given as a value
}

const (
	inputPackage = "app/input."
	apiPackage   = "app/api."
	webPackage   = "go.laravel.com/web."
)

func (w *walk) visit(f *function) {
	if w.seen[f] {
		return
	}
	w.seen[f] = true
	status := map[*ast.CallExpr]int{}
	called := map[ast.Expr]bool{}
	ast.Inspect(f.declaration.Body, func(node ast.Node) bool {
		switch node := node.(type) {
		case *ast.CallExpr:
			called[ast.Unparen(node.Fun)] = true
			w.call(f, node, status)
		case *ast.Ident, *ast.SelectorExpr:
			expression := node.(ast.Expr)
			if called[expression] {
				return true
			}
			switch name := fullName(f.info, expression); name {
			case apiPackage + "OK":
				w.given = append(w.given, http.StatusOK)
			case apiPackage + "Created":
				w.given = append(w.given, http.StatusCreated)
			case "":
			default:
				w.follow(name)
			}
			_, isSelector := node.(*ast.SelectorExpr)

			return !isSelector
		}

		return true
	})
}

func (w *walk) follow(name string) {
	if next := w.source.functions[name]; next != nil && (strings.Contains(name, "app/handlers/") || strings.Contains(name, "app/content.")) {
		w.visit(next)
	}
}

func (w *walk) call(f *function, call *ast.CallExpr, status map[*ast.CallExpr]int) {
	name := fullName(f.info, call.Fun)
	switch name {
	case inputPackage + "F":
		w.field(f, call)
	case apiPackage + "OK", apiPackage + "Created", apiPackage + "WithMeta", apiPackage + "Page":
		a := answer{status: http.StatusOK, page: name == apiPackage+"Page", data: typeOf(f.info, call.Args[0])}
		switch {
		case name == apiPackage+"Created":
			a.status = http.StatusCreated
		case a.page:
			a.data = typeOf(f.info, call.Args[1])
		case name == apiPackage+"WithMeta":
			a.meta = typeOf(f.info, call.Args[1])
		}
		if given, ok := status[call]; ok {
			a.status = given
		}
		w.into.answers = append(w.into.answers, a)
	case webPackage + "NoContent":
		w.into.answers = append(w.into.answers, answer{status: http.StatusNoContent})
	case webPackage + "Download", webPackage + "StreamDownload", webPackage + "File":
		w.into.answers = append(w.into.answers, answer{status: http.StatusOK, file: true})
	case "(*" + webPackage + "Response).WithStatus":
		inner, isCall := ast.Unparen(call.Fun.(*ast.SelectorExpr).X).(*ast.CallExpr)
		if value := f.info.Types[call.Args[0]].Value; isCall && value != nil {
			given, _ := constant.Int64Val(value)
			status[inner] = int(given)
		}
	case "(*" + webPackage + "Request).PathInt":
		if value, ok := text(f.info, call.Args[0]); ok {
			w.into.integers = append(w.into.integers, value)
		}
	case "(net/url.Values).Get":
		if value, ok := text(f.info, call.Args[0]); ok {
			w.into.queries = append(w.into.queries, value)
		}
	case "":
		if gives(f.info, call.Fun) {
			w.late = append(w.late, answer{data: typeOf(f.info, call.Args[0])})
		}
	default:
		w.follow(name)
	}
}

// gives tells whether an expression is a variable of the type of api.OK.
func gives(info *types.Info, expression ast.Expr) bool {
	signature, ok := info.TypeOf(expression).(*types.Signature)

	return ok && signature.Params().Len() == 1 && signature.Results().Len() == 1 &&
		types.TypeString(signature.Params().At(0).Type(), nil) == "any" &&
		types.TypeString(signature.Results().At(0).Type(), nil) == "*"+webPackage+"Response"
}

func (w *walk) field(f *function, call *ast.CallExpr) {
	name, ok := text(f.info, call.Args[0])
	if !ok {
		// A function that names the field gives the name to its only caller.
		w.into.dynamic = append(w.into.dynamic, types.ExprString(call))

		return
	}
	found := field{name: name}
	for _, argument := range call.Args[1:] {
		if words, ok := text(f.info, argument); ok {
			for one := range strings.SplitSeq(words, "|") {
				name, parameters, has := strings.Cut(one, ":")
				r := rule{name: name}
				if has {
					r.parameters = strings.Split(parameters, ",")
				}
				found.rules = append(found.rules, r)
			}

			continue
		}
		made, isCall := ast.Unparen(argument).(*ast.CallExpr)
		if isCall && fullName(f.info, made.Fun) == inputPackage+"In" {
			values, known := w.source.list(f.info, made)
			found.rules = append(found.rules, rule{name: "in", parameters: values, open: !known})

			continue
		}
		found.rules = append(found.rules, rule{name: types.ExprString(argument), open: true})
	}
	w.into.fields = append(w.into.fields, found)
}

// list gives the texts of the arguments of a call, and false when one is only known while the
// server runs.
func (s *source) list(info *types.Info, call *ast.CallExpr) ([]string, bool) {
	if !call.Ellipsis.IsValid() {
		return texts(info, call.Args)
	}
	var object types.Object
	switch last := ast.Unparen(call.Args[len(call.Args)-1]).(type) {
	case *ast.Ident:
		object = info.Uses[last]
	case *ast.SelectorExpr:
		object = info.Uses[last.Sel]
	}
	if object == nil || object.Pkg() == nil {
		return nil, false
	}
	begins := s.variables[object.Pkg().Path()+"."+object.Name()]
	value, isList := begins.value.(*ast.CompositeLit)
	if !isList {
		return nil, false
	}

	return texts(begins.info, value.Elts)
}

func texts(info *types.Info, expressions []ast.Expr) ([]string, bool) {
	var all []string
	for _, expression := range expressions {
		value, ok := text(info, expression)
		if !ok {
			return nil, false
		}
		all = append(all, value)
	}

	return all, true
}

func text(info *types.Info, expression ast.Expr) (string, bool) {
	value := info.Types[expression].Value
	if value == nil || value.Kind() != constant.String {
		return "", false
	}

	return constant.StringVal(value), true
}

func typeOf(info *types.Info, expression ast.Expr) types.Type {
	return types.Default(info.TypeOf(expression))
}

func fullName(info *types.Info, expression ast.Expr) string {
	switch e := ast.Unparen(expression).(type) {
	case *ast.IndexExpr:
		return fullName(info, e.X)
	case *ast.IndexListExpr:
		return fullName(info, e.X)
	case *ast.Ident:
		if function, ok := info.Uses[e].(*types.Func); ok {
			return function.Origin().FullName()
		}
	case *ast.SelectorExpr:
		if function, ok := info.Uses[e.Sel].(*types.Func); ok {
			return function.Origin().FullName()
		}
	}

	return ""
}

func number(value string) (float64, bool) {
	n, err := strconv.ParseFloat(value, 64)

	return n, err == nil
}
