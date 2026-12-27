package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var narrowCastTargets = map[string]string{
	"uint8":  "MaxUint8",
	"uint16": "MaxUint16",
	"uint32": "MaxUint32",
	"int8":   "MaxInt8",
	"int16":  "MaxInt16",
	"int32":  "MaxInt32",
}

func isSafeNarrowCall(expr ast.Expr) bool {
	ce, ok := expr.(*ast.CallExpr)
	if !ok {
		return false
	}
	sel, ok := ce.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	switch sel.Sel.Name {
	case "Sizeof", "Uint16", "Uint32":
		return true
	case "Call":
		if id, ok := sel.X.(*ast.Ident); ok && strings.HasPrefix(id.Name, "proc") {
			return true
		}
	}
	if id, ok := ce.Fun.(*ast.Ident); ok {
		if _, narrow := narrowCastTargets[id.Name]; narrow || id.Name == "byte" {
			return true
		}
	}
	return false
}

func hasUpperBoundGuard(body *ast.BlockStmt, maxConst string) bool {
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		if found {
			return false
		}
		switch node := n.(type) {
		case *ast.SelectorExpr:
			if id, ok := node.X.(*ast.Ident); ok && id.Name == "math" && node.Sel.Name == maxConst {
				found = true
				return false
			}
		case *ast.BinaryExpr:
			if node.Op == token.LEQ || node.Op == token.LSS || node.Op == token.GTR || node.Op == token.GEQ {
				if _, ok := node.Y.(*ast.BasicLit); ok {
					found = true
					return false
				}
			}
		}
		return true
	})
	return found
}

func collectSafeVars(ft *ast.FuncType, body *ast.BlockStmt) map[string]bool {
	safe := map[string]bool{}
	if ft != nil && ft.Params != nil {
		for _, field := range ft.Params.List {
			if id, ok := field.Type.(*ast.Ident); ok {
				if _, narrow := narrowCastTargets[id.Name]; narrow || id.Name == "byte" || id.Name == "uintptr" {
					for _, name := range field.Names {
						safe[name.Name] = true
					}
				}
			}
		}
	}
	ast.Inspect(body, func(n ast.Node) bool {
		as, ok := n.(*ast.AssignStmt)
		if !ok || len(as.Lhs) == 0 || len(as.Rhs) == 0 {
			return true
		}
		if id, ok := as.Lhs[0].(*ast.Ident); ok && isSafeNarrowCall(as.Rhs[0]) {
			safe[id.Name] = true
		}
		return true
	})
	return safe
}

func checkFuncBodyNarrowing(
	fset *token.FileSet,
	ft *ast.FuncType,
	body *ast.BlockStmt,
	relPath string,
) []string {
	if body == nil {
		return nil
	}
	safeVars := collectSafeVars(ft, body)
	var findings []string
	ast.Inspect(body, func(n ast.Node) bool {
		ce, ok := n.(*ast.CallExpr)
		if !ok || len(ce.Args) != 1 {
			return true
		}
		id, ok := ce.Fun.(*ast.Ident)
		if !ok {
			return true
		}
		maxConst, isNarrow := narrowCastTargets[id.Name]
		if !isNarrow {
			return true
		}
		arg := ce.Args[0]
		if _, isLit := arg.(*ast.BasicLit); isLit {
			return true
		}
		if _, isIdx := arg.(*ast.IndexExpr); isIdx {
			return true
		}
		if isSafeNarrowCall(arg) {
			return true
		}
		if varID, ok := arg.(*ast.Ident); ok && safeVars[varID.Name] {
			return true
		}
		if hasUpperBoundGuard(body, maxConst) {
			return true
		}
		pos := fset.Position(ce.Pos())
		findings = append(findings, fmt.Sprintf(
			"%s:%d: unguarded integer narrowing cast to %s without upper-bound guard",
			relPath, pos.Line, id.Name,
		))
		return true
	})
	return findings
}

func findUnguardedIntNarrowing(fset *token.FileSet, file *ast.File, relPath string) []string {
	var findings []string
	ast.Inspect(file, func(n ast.Node) bool {
		switch fn := n.(type) {
		case *ast.FuncDecl:
			findings = append(findings, checkFuncBodyNarrowing(fset, fn.Type, fn.Body, relPath)...)
		case *ast.FuncLit:
			findings = append(findings, checkFuncBodyNarrowing(fset, fn.Type, fn.Body, relPath)...)
		}
		return true
	})
	return findings
}

func TestNoUnguardedIntNarrowing(t *testing.T) {
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}
	fset := token.NewFileSet()
	var findings []string
	for _, root := range []string{"cmd", "internal"} {
		err := filepath.WalkDir(filepath.Join(repoRoot, root), func(path string, d fs.DirEntry, werr error) error {
			if werr != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return werr
			}
			f, perr := parser.ParseFile(fset, path, nil, 0)
			if perr != nil {
				return perr
			}
			rel, _ := filepath.Rel(repoRoot, path)
			findings = append(findings, findUnguardedIntNarrowing(fset, f, filepath.ToSlash(rel))...)
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", root, err)
		}
	}
	if len(findings) > 0 {
		t.Fatalf("found unguarded integer narrowing casts:\n%s", strings.Join(findings, "\n"))
	}
}

func TestSecurityASTDetectsUnguardedIntNarrowing(t *testing.T) {
	fset := token.NewFileSet()
	badSrc := `package sample
import "syscall"
func isProcessAlive(pid int) bool {
	h, err := syscall.OpenProcess(syscall.PROCESS_QUERY_INFORMATION, false, uint32(pid))
	if err != nil {
		return false
	}
	_ = syscall.CloseHandle(h)
	return true
}`
	badFile, err := parser.ParseFile(fset, "bad.go", badSrc, 0)
	if err != nil {
		t.Fatalf("parse badSrc: %v", err)
	}
	if got := findUnguardedIntNarrowing(fset, badFile, "bad.go"); len(got) == 0 {
		t.Fatalf("expected finding for unguarded uint32(pid) cast")
	}

	goodSrc := `package sample
import (
	"math"
	"syscall"
)
func isProcessAlive(pid int) bool {
	if pid <= 0 || pid > math.MaxUint32 {
		return false
	}
	h, err := syscall.OpenProcess(syscall.PROCESS_QUERY_INFORMATION, false, uint32(pid))
	if err != nil {
		return false
	}
	_ = syscall.CloseHandle(h)
	return true
}`
	goodFile, err := parser.ParseFile(fset, "good.go", goodSrc, 0)
	if err != nil {
		t.Fatalf("parse goodSrc: %v", err)
	}
	if got := findUnguardedIntNarrowing(fset, goodFile, "good.go"); len(got) != 0 {
		t.Fatalf("expected zero findings for guarded cast, got: %v", got)
	}
	_ = os.DevNull
}
