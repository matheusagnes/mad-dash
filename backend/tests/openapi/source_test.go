package openapi_test

import (
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"net/http"
	"regexp"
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
	w := &walk{source: s, into: o, seen: map[*function]bool{}, bound: map[types.Object][]string{}, typed: map[types.Object]types.Type{}, entered: map[string]bool{}}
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
	// bound are the texts of the parameters of the functions that are being read, and entered
	// the calls that gave them.
	bound   map[types.Object][]string
	typed   map[types.Object]types.Type // the same for a parameter that takes anything
	entered map[string]bool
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
			if selector, ok := ast.Unparen(node.Fun).(*ast.SelectorExpr); ok {
				called[selector.Sel] = true
			}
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
			case webPackage + "NoContent":
				w.into.answers = append(w.into.answers, answer{status: http.StatusNoContent})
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
	if next := w.source.functions[name]; next != nil && isAbout(name, next) {
		w.visit(next)
	}
}

// isAbout tells whether a function says something of a request: it gives rules or an answer.
func isAbout(name string, f *function) bool {
	if strings.HasPrefix(name, apiPackage) || strings.HasPrefix(name, inputPackage) {
		return false // call reads these by itself
	}
	if strings.Contains(name, "app/handlers/") || strings.Contains(name, "app/content.") {
		return true
	}
	results := f.info.Defs[f.declaration.Name].Type().(*types.Signature).Results()
	for i := range results.Len() {
		if one := types.TypeString(results.At(i).Type(), nil); one == "[]"+inputPackage+"Field" || one == inputPackage+"Field" || one == "*"+webPackage+"Response" {
			return true
		}
	}

	return false
}

// enter is follow for a call, whose texts are the ones of the parameters: the same function
// may give a rule to more than one field.
func (w *walk) enter(f *function, name string, call *ast.CallExpr) {
	next := w.source.functions[name]
	if next == nil {
		return
	}
	parameters := next.info.Defs[next.declaration.Name].Type().(*types.Signature).Params()
	key, changed := name, false
	for i := range min(parameters.Len(), len(call.Args)) {
		if values := w.values(f, call.Args[i]); values != nil {
			w.bound[parameters.At(i)] = values
			key, changed = key+"|"+strings.Join(values, ","), true
		}
	}
	for i, given := range given(f.info, call) {
		if i < parameters.Len() && types.TypeString(parameters.At(i).Type(), nil) == "any" {
			w.typed[parameters.At(i)] = given
			key, changed = key+"|"+types.TypeString(given, nil), true
		}
	}
	if changed && !w.entered[key] {
		w.entered[key] = true
		delete(w.seen, next)
	}
	w.follow(name)
}

// given are the types of the arguments of a call, also when another call gives all of them.
func given(info *types.Info, call *ast.CallExpr) []types.Type {
	var all []types.Type
	for _, argument := range call.Args {
		if tuple, ok := info.TypeOf(argument).(*types.Tuple); ok {
			for i := range tuple.Len() {
				all = append(all, tuple.At(i).Type())
			}

			continue
		}
		all = append(all, typeOf(info, argument))
	}

	return all
}

// typeOf is the type of what a call answers with, or the one that was given to its function.
func (w *walk) typeOf(f *function, expression ast.Expr) types.Type {
	if name, ok := ast.Unparen(expression).(*ast.Ident); ok && w.typed[f.info.Uses[name]] != nil {
		return w.typed[f.info.Uses[name]]
	}

	return typeOf(f.info, expression)
}

// unknown is in the place of a number that is only known while the server runs.
const unknown = "?"

var verb = regexp.MustCompile(`%[ds]`)

// values are the texts that an expression may have: a constant, a parameter, the variable of
// a loop over a list that is written there, or some of them together.
func (w *walk) values(f *function, expression ast.Expr) []string {
	if value, ok := text(f.info, expression); ok {
		return []string{value}
	}
	switch e := ast.Unparen(expression).(type) {
	case *ast.CallExpr:
		format, ok := "", false
		if fullName(f.info, e.Fun) == "fmt.Sprintf" {
			format, ok = text(f.info, e.Args[0])
		}
		if !ok {
			return nil
		}
		for _, argument := range e.Args[1:] {
			value := unknown
			if known := f.info.Types[argument].Value; known != nil {
				value = strings.Trim(known.ExactString(), `"`)
			}
			if at := verb.FindStringIndex(format); at != nil {
				format = format[:at[0]] + value + format[at[1]:]
			}
		}

		return []string{format}
	case *ast.BinaryExpr:
		var all []string
		for _, left := range w.values(f, e.X) {
			for _, right := range w.values(f, e.Y) {
				all = append(all, left+right)
			}
		}

		return all
	case *ast.Ident:
		object := f.info.Uses[e]
		if values := w.bound[object]; values != nil {
			return values
		}
		var all []string
		ast.Inspect(f.declaration.Body, func(node ast.Node) bool {
			loop, ok := node.(*ast.RangeStmt)
			if !ok {
				return true
			}
			variable, isName := loop.Value.(*ast.Ident)
			list, isList := loop.X.(*ast.CompositeLit)
			if isName && isList && object != nil && f.info.Defs[variable] == object {
				all, _ = texts(f.info, list.Elts)
			}

			return true
		})

		return all
	}

	return nil
}

func (w *walk) call(f *function, call *ast.CallExpr, status map[*ast.CallExpr]int) {
	name := fullName(f.info, call.Fun)
	switch name {
	case inputPackage + "F":
		w.field(f, call)
	case apiPackage + "OK", apiPackage + "Created", apiPackage + "WithMeta", apiPackage + "Page":
		a := answer{status: http.StatusOK, page: name == apiPackage+"Page", data: w.typeOf(f, call.Args[0])}
		switch {
		case name == apiPackage+"Created":
			a.status = http.StatusCreated
		case a.page:
			a.data = w.typeOf(f, call.Args[1])
		case name == apiPackage+"WithMeta":
			a.meta = w.typeOf(f, call.Args[1])
		}
		if given, ok := status[call]; ok {
			a.status = given
		}
		w.into.answers = append(w.into.answers, a)
	case webPackage + "NoContent":
		w.into.answers = append(w.into.answers, answer{status: http.StatusNoContent})
	case webPackage + "Download", webPackage + "StreamDownload", webPackage + "File", webPackage + "Attachment", webPackage + "Stream":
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
			w.late = append(w.late, answer{data: w.typeOf(f, call.Args[0])})
		}
	default:
		w.enter(f, name, call)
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
	names := w.values(f, call.Args[0])
	if names == nil {
		w.into.dynamic = append(w.into.dynamic, types.ExprString(call))

		return
	}
	found := field{}
	for _, argument := range call.Args[1:] {
		if words := w.values(f, argument); len(words) == 1 {
			for one := range strings.SplitSeq(words[0], "|") {
				name, parameters, has := strings.Cut(one, ":")
				if strings.Contains(parameters, unknown) {
					continue
				}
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
	for _, name := range names {
		found.name = name
		w.into.fields = append(w.into.fields, found)
	}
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
