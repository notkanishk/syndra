package main

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// Every field this add-on decodes off the target, checked against what the
// target actually answered.
//
// This is the guard the branch was missing, and its absence cost the whole life
// of one operation. `audit.query` answers `message_timestamp` as an INTEGER;
// `smbActivity` decoded it as a string; `encoding/json` failed the entire
// response; `activity.get` returned "the audit log could not be read" every
// time it was ever called. Two suites were green, and the recorded fixture
// agreed with the code — because the fixture recorded key NAMES, and the names
// were right. It was the TYPES that disagreed.
//
// So this reads the add-on's own source for the struct behind every
// `nas.call(ctx, ...)`, and asserts each json tag against `truenas_observed.json`:
// the key exists on the target, and the Go type can hold what the target puts
// in it. It also fails on a method decoded here that the recorder never asked
// about — an unrecorded read is a fixture that cannot disagree with anything.

type recordedRead struct {
	Keys  []string          `json:"keys"`
	Types map[string]string `json:"types"`
	// Nested is the same shape one level down, for every key the target
	// answered with an object. `dict` on its own is not a shape — it says a
	// decoder needs a struct there and nothing about what belongs in it, which
	// left every inner field exactly as unchecked as the types were before they
	// were recorded at all. `sharing.smb.query` answers `audit` as a dict; the
	// add-on read `enable` out of it and ignored `watch_list`, and the share
	// was reported as watching a member it was scoped away from.
	Nested map[string]recordedRead `json:"nested"`
}

// typeOf resolves a possibly dotted field against the recording.
func (r recordedRead) typeOf(field string) (string, bool) {
	parent, child, nested := strings.Cut(field, ".")
	if !nested {
		t, ok := r.Types[field]
		return t, ok
	}
	inner, ok := r.Nested[parent]
	if !ok {
		return "", false
	}
	return inner.typeOf(child)
}

// keysAt names what the target answered at the level a field lives on, so the
// failure says what was there instead.
func (r recordedRead) keysAt(field string) []string {
	parent, child, nested := strings.Cut(field, ".")
	if !nested {
		return r.Keys
	}
	inner, ok := r.Nested[parent]
	if !ok {
		return r.Keys
	}
	return inner.keysAt(child)
}

func loadRecording(t *testing.T) map[string]recordedRead {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "contract", "truenas_observed.json"))
	if err != nil {
		t.Fatalf("the recording is what this guard checks against: %v", err)
	}
	var doc struct {
		Reads map[string]json.RawMessage `json:"reads"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("decode recording: %v", err)
	}
	out := map[string]recordedRead{}
	for method, body := range doc.Reads {
		var r recordedRead
		// A read recorded as a bare value (`system.version` answers a string)
		// has no field shape. Registered as present with no types, so the
		// coverage half still counts it.
		_ = json.Unmarshal(body, &r)
		out[method] = r
	}
	return out
}

// decodeSite is one `nas.call(ctx, "method", …, &target)`: the Go type
// behind the target, and its fields when that is a struct, inline or named.
type decodeSite struct {
	Method string
	Pos    string
	Type   string            // the target's declared type, as written
	Fields map[string]string // json tag -> Go type expression
	// Optional names the fields tagged `nas:"optional"`, the same tag the
	// strict decode reads (compat.Require). The target may legitimately omit
	// these, so their ABSENCE from the recording proves nothing; if the
	// recording does carry one, its type is still checked.
	Optional map[string]bool
}

func findDecodeSites(t *testing.T) []decodeSite {
	t.Helper()
	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, ".", func(fi os.FileInfo) bool {
		return !strings.HasSuffix(fi.Name(), "_test.go")
	}, parser.ParseComments)
	if err != nil {
		t.Fatalf("parse package: %v", err)
	}

	// The package's named struct types, so a target declared as one is read
	// as the struct behind it.
	named := map[string]*ast.StructType{}
	for _, pkg := range pkgs {
		for _, file := range pkg.Files {
			ast.Inspect(file, func(n ast.Node) bool {
				if spec, ok := n.(*ast.TypeSpec); ok {
					if st, ok := spec.Type.(*ast.StructType); ok {
						named[spec.Name.Name] = st
					}
				}
				return true
			})
		}
	}
	structBehind := func(expr ast.Expr) *ast.StructType { return structBehindIn(expr, named) }

	var sites []decodeSite
	for _, pkg := range pkgs {
		for _, file := range pkg.Files {
			for _, decl := range file.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				if !ok || fn.Body == nil {
					continue
				}
				// Source order, so the nearest preceding declaration of a name
				// is the one in scope at the call.
				inScope := map[string]ast.Expr{}
				ast.Inspect(fn.Body, func(n ast.Node) bool {
					if spec, ok := n.(*ast.ValueSpec); ok {
						for _, name := range spec.Names {
							if spec.Type != nil {
								inScope[name.Name] = spec.Type
							}
						}
						return true
					}
					call, ok := n.(*ast.CallExpr)
					if !ok || len(call.Args) != 4 {
						return true
					}
					sel, ok := call.Fun.(*ast.SelectorExpr)
					if !ok || sel.Sel.Name != "call" {
						return true
					}
					lit, ok := call.Args[1].(*ast.BasicLit)
					if !ok || lit.Kind != token.STRING {
						// A method chosen at runtime. Allowed only where
						// nothing is decoded — see the exemption test below.
						return true
					}
					method := strings.Trim(lit.Value, `"`)
					unary, ok := call.Args[3].(*ast.UnaryExpr)
					if !ok || unary.Op != token.AND {
						return true
					}
					ident, ok := unary.X.(*ast.Ident)
					if !ok {
						return true
					}
					typ, ok := inScope[ident.Name]
					if !ok {
						return true
					}
					site := decodeSite{Method: method, Pos: fset.Position(call.Pos()).String(), Type: types.ExprString(typ)}
					if st := structBehind(typ); st != nil {
						// A string, a map or a named id type has no field shape
						// to disagree about.
						site.Fields, site.Optional = jsonFields(st, structBehind)
					}
					sites = append(sites, site)
					return true
				})
			}
		}
	}
	return sites
}

// structBehindIn unwraps `struct{…}`, a named struct type, and a slice of
// either, and nothing else.
func structBehindIn(expr ast.Expr, named map[string]*ast.StructType) *ast.StructType {
	switch v := expr.(type) {
	case *ast.StructType:
		return v
	case *ast.Ident:
		return named[v.Name]
	case *ast.ArrayType:
		return structBehindIn(v.Elt, named)
	case *ast.StarExpr:
		return structBehindIn(v.X, named)
	}
	return nil
}

func jsonFields(st *ast.StructType, structBehind func(ast.Expr) *ast.StructType) (fields map[string]string, optional map[string]bool) {
	fields, optional = map[string]string{}, map[string]bool{}
	for _, f := range st.Fields.List {
		if f.Tag == nil {
			continue
		}
		tag := reflect.StructTag(strings.Trim(f.Tag.Value, "`")).Get("json")
		name := strings.Split(tag, ",")[0]
		if name == "" || name == "-" {
			continue
		}
		fields[name] = typeName(f.Type)
		// An inline struct is a nesting the target answered as an object, and
		// its fields are checked against the recording's own nesting. Recorded
		// under a dotted name so one flat map still carries both levels.
		if inner := structBehind(f.Type); inner != nil {
			innerFields, innerOptional := jsonFields(inner, structBehind)
			for k, v := range innerFields {
				fields[name+"."+k] = v
			}
			for k := range innerOptional {
				optional[name+"."+k] = true
			}
		}
		if reflect.StructTag(strings.Trim(f.Tag.Value, "`")).Get("nas") == "optional" {
			optional[name] = true
		}
	}
	return fields, optional
}

func typeName(expr ast.Expr) string {
	switch v := expr.(type) {
	case *ast.Ident:
		return v.Name
	case *ast.StarExpr:
		return typeName(v.X)
	case *ast.SelectorExpr:
		return typeName(v.X) + "." + v.Sel.Name
	case *ast.ArrayType:
		return "[]" + typeName(v.Elt)
	case *ast.MapType:
		return "map"
	case *ast.StructType:
		return "struct"
	case *ast.InterfaceType:
		return "any"
	}
	return "?"
}

// canHold answers whether a Go type can receive what the target puts there.
//
// Deliberately strict about the one pair that has already cost a whole feature:
// a string field never holds a number, whatever the number looks like. Loose
// where looseness is safe — `json.RawMessage` holds anything by construction,
// and that is how a payload whose shape varies is decoded safely.
func canHold(goType, jsonType string) bool {
	// apiID keeps whatever token arrived (subjects.go), as a RawMessage does.
	if goType == "json.RawMessage" || goType == "any" || goType == "apiID" {
		return true
	}
	for _, jt := range strings.Split(jsonType, "|") {
		if !holdsOne(goType, jt) {
			return false
		}
	}
	return true
}

func holdsOne(goType, jsonType string) bool {
	switch jsonType {
	case "null":
		// The field was null in every row sampled. Nothing was observed, so
		// nothing is asserted — Go decodes a JSON null into any type's zero.
		return true
	case "str":
		return goType == "string"
	case "int":
		switch goType {
		case "int", "int8", "int16", "int32", "int64", "uint", "uint64", "float32", "float64", "json.Number":
			return true
		}
		return false
	case "float":
		// NOT an integer type. `json` refuses a fractional number into an int,
		// and refusing it fails the WHOLE response, not the field.
		return goType == "float32" || goType == "float64" || goType == "json.Number"
	case "bool":
		return goType == "bool"
	case "dict":
		// A struct, a map, or a named type that is one of those. Never a
		// scalar and never a slice: both fail the whole response.
		return !isScalar(goType) && !strings.HasPrefix(goType, "[]")
	case "list":
		return strings.HasPrefix(goType, "[]") || goType == "map"
	}
	return true
}

// isScalar names the Go types that cannot receive a JSON object or array.
func isScalar(goType string) bool {
	switch goType {
	case "string", "bool",
		"int", "int8", "int16", "int32", "int64",
		"uint", "uint8", "uint16", "uint32", "uint64",
		"float32", "float64":
		return true
	}
	return false
}

// unrecorded are the fields the recorder does not ask for: the baseline
// capture holds them (compat_deps.go), and the strict decode refuses a reply
// without them. group.query's users: scripts/lib/record-truenas.py selects
// four fields (groupMembers). user.query's roles and sudo lists (nasUser.administers, addon-contract
// 11.1, 29 Dec 2026): the recorder selects them from then on, and the 25.10.7 method schema lists all
// three on user.query's reply; the capture before it did not ask. Drop them at the next re-record.
var unrecorded = map[string]bool{"group.query.users": true,
	"user.query.roles": true, "user.query.sudo_commands": true, "user.query.sudo_commands_nopasswd": true}

func TestEveryDecodedFieldMatchesWhatTheTargetAnswered(t *testing.T) {
	recording := loadRecording(t)
	sites := findDecodeSites(t)
	if len(sites) == 0 {
		t.Fatal("no decode sites found — this guard has stopped looking at anything")
	}

	for _, site := range sites {
		if site.Fields == nil {
			continue // a string, a map or an id: no field shape
		}
		read, recorded := recording[site.Method]
		if !recorded {
			t.Errorf("%s decodes %s and the recorder never asks the target about it. "+
				"Add it to scripts/lib/record-truenas.py and re-record: an unrecorded "+
				"read is a fixture that cannot disagree with the target.", site.Pos, site.Method)
			continue
		}
		if len(read.Types) == 0 {
			continue // recorded as a bare value; no field shape to check
		}
		for field, goType := range site.Fields {
			jsonType, present := read.typeOf(field)
			if !present {
				if site.Optional[field] || unrecorded[site.Method+"."+field] {
					// Marked as one the target may omit, with a reason. Nothing
					// was observed, so nothing is asserted.
					continue
				}
				t.Errorf("%s decodes %s.%s and the target does not answer with that key "+
					"(it answers %v). If the target only sometimes sends it, tag the "+
					"field `nas:\"optional\"` and say which case omits it.",
					site.Pos, site.Method, field, read.keysAt(field))
				continue
			}
			if !canHold(goType, jsonType) {
				t.Errorf("%s decodes %s.%s into a %s and the target answers %s. "+
					"encoding/json fails the WHOLE response on this, not the field — "+
					"which is exactly how activity.get stayed broken for its entire life.",
					site.Pos, site.Method, field, goType, jsonType)
			}
		}
	}
}

// Every call site decodes into a type registered for its method in deps, so
// the version check compares, and the strict decode holds, the very type the
// code reads (design-version-check §5). An inline struct is never registered:
// name it. The check's own reads run before there is a report (deps).
func TestEveryDecodeSitesTypeIsRegistered(t *testing.T) {
	sites := findDecodeSites(t)
	if len(sites) == 0 {
		t.Fatal("no decode sites found — this guard has stopped looking at anything")
	}
	own := map[string]bool{"system.version": true, "auth.me": true, "core.get_methods": true}
	for _, site := range sites {
		if own[site.Method] {
			continue
		}
		registered := map[string]bool{}
		for _, r := range deps[site.Method].Replies {
			registered[strings.ReplaceAll(reflect.TypeOf(r).String(), "main.", "")] = true
		}
		if !registered[site.Type] {
			t.Errorf("%s decodes %s into %s, which deps does not register for it", site.Pos, site.Method, site.Type)
		}
	}
}

// A method name chosen at runtime is allowed, and only where nothing is
// decoded. `targetHealth` picks its four methods from a table and reads each
// into a `json.RawMessage`, which has no shape to check; a dynamic method
// decoding into a struct would slip past the guard above in silence.
func TestADynamicMethodNameDecodesNothingStructured(t *testing.T) {
	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, ".", func(fi os.FileInfo) bool {
		return !strings.HasSuffix(fi.Name(), "_test.go")
	}, parser.ParseComments)
	if err != nil {
		t.Fatalf("parse package: %v", err)
	}
	for _, pkg := range pkgs {
		for _, file := range pkg.Files {
			ast.Inspect(file, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok || len(call.Args) != 4 {
					return true
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				if !ok || sel.Sel.Name != "call" {
					return true
				}
				if _, literal := call.Args[1].(*ast.BasicLit); literal {
					return true
				}
				// Dynamic. The destination must be something with no shape.
				unary, ok := call.Args[3].(*ast.UnaryExpr)
				if !ok {
					return true
				}
				ident, ok := unary.X.(*ast.Ident)
				if !ok || (ident.Name != "raw" && ident.Name != "out") {
					t.Errorf("%s calls a runtime-chosen method and decodes into %s. "+
						"The shape guard cannot see which method that is, so the "+
						"destination must be a json.RawMessage.",
						fset.Position(call.Pos()), typeName(unary.X))
				}
				return true
			})
		}
	}
}

// The type rule, asserted directly.
//
// A mutation test cannot reach it from the decode sites: every field there is
// used downstream in a type-constrained way, so changing one to the wrong type
// fails the compiler before it reaches this guard. That is a good property and
// it is not the property being checked here — the guard has to reject a
// mismatch that WOULD compile, which is what a fresh struct on a new read is.
func TestTheTypeRuleRejectsWhatEncodingJSONRejects(t *testing.T) {
	rejects := []struct{ goType, jsonType string }{
		// The one that cost a whole operation.
		{"string", "int"},
		{"string", "bool"},
		{"int64", "str"},
		// A fractional number into an integer fails the WHOLE response.
		{"int64", "float"},
		{"bool", "str"},
		{"string", "dict"},
		{"[]string", "str"},
	}
	for _, c := range rejects {
		if canHold(c.goType, c.jsonType) {
			t.Errorf("a %s must not be offered %s", c.goType, c.jsonType)
		}
	}

	accepts := []struct{ goType, jsonType string }{
		{"string", "str"},
		{"int64", "int"},
		{"float64", "float"},
		{"float64", "int"},
		{"bool", "bool"},
		{"json.RawMessage", "dict"},
		{"json.RawMessage", "int"},
		{"struct", "dict"},
		{"[]string", "list"},
		// Null in every row sampled: nothing was observed, nothing is claimed.
		{"string", "null"},
		// Genuinely two types on the wire; only a type that holds both passes.
		{"json.RawMessage", "str|int"},
	}
	for _, c := range accepts {
		if !canHold(c.goType, c.jsonType) {
			t.Errorf("a %s must accept %s", c.goType, c.jsonType)
		}
	}
}
