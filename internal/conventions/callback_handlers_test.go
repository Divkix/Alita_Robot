package conventions

import (
	"go/ast"
	"go/token"
	"path/filepath"
	"slices"
	"testing"
)

// TestCallbackHandlersDecodeTheirData fails on a handlers.NewCallback whose
// handler never reaches decodeCallbackData: prefix routing alone lets a stale,
// foreign or malformed button run it unchecked.
func TestCallbackHandlersDecodeTheirData(t *testing.T) {
	files := productionFiles(t)
	decoding := decodingFuncs(files)
	for _, f := range files {
		ast.Inspect(f.file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || !isSelector(call.Fun, "handlers", "NewCallback") || len(call.Args) != 2 {
				return true
			}
			if name := funcName(call.Args[1]); !decoding[filepath.Dir(f.path)+"."+name] {
				t.Errorf("%s: %s never calls decodeCallbackData; check query.Data with decodeCallbackData(query.Data, namespace)", f.pos(call), name)
			}
			return true
		})
	}
}

// decodingFuncs returns "dir.name" for every function, and every package
// variable a function call initialises, that reaches decodeCallbackData
// through its own package.
func decodingFuncs(files []goFile) map[string]bool {
	calls := map[string][]string{}
	decoding := map[string]bool{}
	for _, f := range files {
		dir := filepath.Dir(f.path)
		for _, decl := range f.file.Decls {
			switch decl := decl.(type) {
			case *ast.FuncDecl:
				if decl.Body == nil {
					continue
				}
				key := dir + "." + decl.Name.Name
				ast.Inspect(decl.Body, func(n ast.Node) bool {
					if call, ok := n.(*ast.CallExpr); ok {
						callee := funcName(call.Fun)
						decoding[key] = decoding[key] || callee == "decodeCallbackData"
						calls[key] = append(calls[key], dir+"."+callee)
					}
					return true
				})
			case *ast.GenDecl:
				if decl.Tok != token.VAR {
					continue
				}
				for _, spec := range decl.Specs {
					vs := spec.(*ast.ValueSpec)
					if len(vs.Values) != 1 {
						continue
					}
					if call, ok := vs.Values[0].(*ast.CallExpr); ok {
						for _, name := range vs.Names {
							calls[dir+"."+name.Name] = []string{dir + "." + funcName(call.Fun)}
						}
					}
				}
			}
		}
	}
	for changed := true; changed; {
		changed = false
		for caller, callees := range calls {
			if !decoding[caller] && slices.ContainsFunc(callees, func(c string) bool { return decoding[c] }) {
				decoding[caller] = true
				changed = true
			}
		}
	}
	return decoding
}

// funcName is the name an expression calls or refers to: f, x.f and x.y().f
// all give f.
func funcName(e ast.Expr) string {
	switch e := e.(type) {
	case *ast.Ident:
		return e.Name
	case *ast.SelectorExpr:
		return e.Sel.Name
	}
	return ""
}

func isSelector(e ast.Expr, pkg, name string) bool {
	sel, ok := e.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != name {
		return false
	}
	id, ok := sel.X.(*ast.Ident)
	return ok && id.Name == pkg
}
