// Package conventions checks repository-wide coding rules that no linter
// ships: each test walks the production Go files under alita/ and names every
// place that breaks its rule. A rule lives here instead of in AGENTS.md once
// it can be checked.
package conventions

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const root = "../.."

type goFile struct {
	path string // relative to the repository root
	fset *token.FileSet
	file *ast.File
}

// productionFiles parses every non-test Go file under alita/.
func productionFiles(t *testing.T) []goFile {
	t.Helper()
	var files []goFile
	err := filepath.WalkDir(filepath.Join(root, "alita"), func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(p) != ".go" || strings.HasSuffix(p, "_test.go") {
			return err
		}
		fset := token.NewFileSet()
		parsed, err := parser.ParseFile(fset, p, nil, 0)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		files = append(files, goFile{path: filepath.ToSlash(rel), fset: fset, file: parsed})
		return nil
	})
	if err != nil {
		t.Fatalf("parse alita/: %v", err)
	}
	if len(files) == 0 {
		t.Fatal("found no Go files under alita/")
	}
	return files
}

func (f goFile) pos(n ast.Node) string {
	return f.path + ":" + strconv.Itoa(f.fset.Position(n.Pos()).Line)
}

// goroutinesWithoutRecover lists goroutines that predate
// TestGoroutinesRecoverPanics, as "file:enclosing function". Do not add to it:
// begin the new goroutine with defer error_handling.RecoverFromPanic(...).
var goroutinesWithoutRecover = []string{
	"alita/db/cache/loader.go:GetFromCacheOrLoad",
	"alita/modules/aispam.go:DrainAISpamChecksContext",
	"alita/modules/captcha.go:startCaptchaLifecycleTask",
	"alita/modules/federations.go:DrainFederationWalksContext",
	"alita/modules/federations.go:startFedWalk",
	"alita/utils/httpserver/server.go:Stop",
	"alita/utils/shutdown/graceful.go:shutdown",
}

// TestGoroutinesRecoverPanics fails on a go statement whose function does not
// defer error_handling.RecoverFromPanic: a panic in it would kill the process.
func TestGoroutinesRecoverPanics(t *testing.T) {
	files := productionFiles(t)
	recovering := map[string]bool{} // "dir.funcName" of declared functions that recover
	for _, f := range files {
		for _, decl := range f.file.Decls {
			if fn, ok := decl.(*ast.FuncDecl); ok && fn.Body != nil && defersRecover(fn.Body) {
				recovering[filepath.Dir(f.path)+"."+fn.Name.Name] = true
			}
		}
	}
	seen := map[string]bool{}
	for _, f := range files {
		for _, decl := range f.file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			key := f.path + ":" + fn.Name.Name
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				stmt, ok := n.(*ast.GoStmt)
				if !ok {
					return true
				}
				recovers := false
				switch fun := stmt.Call.Fun.(type) {
				case *ast.FuncLit:
					recovers = defersRecover(fun.Body)
				case *ast.Ident:
					recovers = recovering[filepath.Dir(f.path)+"."+fun.Name]
				}
				if recovers {
					return true
				}
				if slices.Contains(goroutinesWithoutRecover, key) {
					seen[key] = true
					return true
				}
				t.Errorf("%s: goroutine in %s does not begin with defer error_handling.RecoverFromPanic(...)", f.pos(stmt), fn.Name.Name)
				return true
			})
		}
	}
	for _, key := range goroutinesWithoutRecover {
		if !seen[key] {
			t.Errorf("goroutinesWithoutRecover lists %s, which no longer starts an unrecovered goroutine: remove the entry", key)
		}
	}
}

// defersRecover reports whether body defers a call to RecoverFromPanic at its
// top level.
func defersRecover(body *ast.BlockStmt) bool {
	for _, stmt := range body.List {
		d, ok := stmt.(*ast.DeferStmt)
		if !ok {
			continue
		}
		if sel, ok := d.Call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "RecoverFromPanic" {
			return true
		}
		if id, ok := d.Call.Fun.(*ast.Ident); ok && id.Name == "RecoverFromPanic" {
			return true
		}
	}
	return false
}

// TestCallbackDataIsEncoded fails when a button's CallbackData is a string
// literal, a concatenation or a fmt.Sprintf: callback data goes through
// alita/utils/callbackcodec, whose 64-byte cap and namespaces the decoders
// rely on.
func TestCallbackDataIsEncoded(t *testing.T) {
	for _, f := range productionFiles(t) {
		ast.Inspect(f.file, func(n ast.Node) bool {
			var value ast.Expr
			switch n := n.(type) {
			case *ast.KeyValueExpr:
				if key, ok := n.Key.(*ast.Ident); ok && key.Name == "CallbackData" {
					value = n.Value
				}
			case *ast.AssignStmt:
				for i, lhs := range n.Lhs {
					if sel, ok := lhs.(*ast.SelectorExpr); ok && sel.Sel.Name == "CallbackData" && i < len(n.Rhs) {
						value = n.Rhs[i]
					}
				}
			}
			if value != nil && builtByHand(value) {
				t.Errorf("%s: CallbackData built by hand; encode it with callbackcodec (encodeCallbackData in alita/modules)", f.pos(value))
			}
			return true
		})
	}
}

func builtByHand(e ast.Expr) bool {
	switch e := e.(type) {
	case *ast.BasicLit:
		return e.Kind == token.STRING
	case *ast.BinaryExpr:
		return e.Op == token.ADD
	case *ast.CallExpr:
		sel, ok := e.Fun.(*ast.SelectorExpr)
		if !ok {
			return false
		}
		pkg, ok := sel.X.(*ast.Ident)
		return ok && pkg.Name == "fmt" && strings.HasPrefix(sel.Sel.Name, "Sprint")
	}
	return false
}

// TestCommandTextComesFromEffectiveMessage fails on ctx.Message.Text and the
// like: a PM group argument is cut from ctx.EffectiveMessage and ctx.Args(),
// while ctx.Message keeps it.
func TestCommandTextComesFromEffectiveMessage(t *testing.T) {
	textFields := []string{"Text", "Caption", "Entities", "CaptionEntities", "GetText", "GetEntities", "GetCaption", "GetCaptionEntities"}
	for _, f := range productionFiles(t) {
		ast.Inspect(f.file, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok || !slices.Contains(textFields, sel.Sel.Name) {
				return true
			}
			msg, ok := sel.X.(*ast.SelectorExpr)
			if !ok || msg.Sel.Name != "Message" {
				return true
			}
			if ctx, ok := msg.X.(*ast.Ident); ok && ctx.Name == "ctx" {
				t.Errorf("%s: ctx.Message.%s keeps a PM group argument; read ctx.EffectiveMessage or ctx.Args()", f.pos(sel), sel.Sel.Name)
			}
			return true
		})
	}
}

// TestGoModHasNoToolchainDirective: go.mod's go line alone sets the Go
// version, so CI and the release image build with the same toolchain.
func TestGoModHasNoToolchainDirective(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "toolchain ") {
			t.Errorf("go.mod has %q: remove it and set the version on the go line", strings.TrimSpace(line))
		}
	}
}
