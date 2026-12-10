package utils

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestLogCallPrivacy statically analyzes every production Log/utils.Log call in
// the repository and fails if any argument passes sensitive data directly
// (identifiers or field selectors such as sub.ID, user.TenantID, subscriptionID,
// accessToken, ...). The logger does NOT redact, so privacy is caller discipline
// per AGENTS.md; this test is the enforcement mechanism (it replaces a fragile
// CI grep).
//
// Safe patterns that are deliberately allowed:
//   - string/numeric literals
//   - comparisons (x != "", a == b, ...) and boolean combinations of them,
//     i.e. presence indicators
//   - len(...)/cap(...) counts
//   - identifiers with a has*/is* prefix (boolean presence convention)
//   - any identifier/field whose name does not look sensitive (indices,
//     durations, panel names, errors, ...)
//
// Limitations (pragmatic name-based heuristic, not data-flow analysis):
//   - It cannot track values through assignments or aliases: logging a variable
//     named "x" that holds a subscription ID is not caught.
//   - Passing a whole domain struct (e.g. Log("%v", sub)) is only caught if the
//     expression's name matches; innocuously named structs slip through.
//   - Sensitive data assembled from literals (fmt.Sprintf("/subscriptions/%s", id)
//     is caught via id, but a fully literal resource ID is not).
//   - A method call named like a sensitive field (obj.ID()) is flagged even
//     though it might return something safe; rename or wrap it if that happens.
//   - Test files, vendor_gocui/, tools/ and hidden directories are skipped.
func TestLogCallPrivacy(t *testing.T) {
	root := findRepoRoot(t)
	fset := token.NewFileSet()
	var violations []string

	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			name := d.Name()
			if path != root && (strings.HasPrefix(name, ".") || name == "vendor_gocui" || name == "vendor" || name == "tools" || name == "testdata" || name == "node_modules") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Errorf("parse %s: %v", path, err)
			return nil
		}
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || !isLogCall(call) {
				return true
			}
			for _, arg := range call.Args {
				ast.Inspect(arg, func(an ast.Node) bool {
					switch e := an.(type) {
					case *ast.BasicLit:
						return false // literals are safe
					case *ast.BinaryExpr:
						switch e.Op {
						case token.EQL, token.NEQ, token.LSS, token.GTR, token.LEQ, token.GEQ, token.LAND, token.LOR:
							return false // comparisons yield booleans: presence indicators
						}
						return true
					case *ast.CallExpr:
						if id, ok := e.Fun.(*ast.Ident); ok && (id.Name == "len" || id.Name == "cap") {
							return false // counts are safe
						}
						return true
					case *ast.Ident:
						if isSensitiveName(e.Name) {
							pos := fset.Position(e.Pos())
							violations = append(violations, pos.String()+": "+e.Name)
						}
						return false
					case *ast.SelectorExpr:
						if isSensitiveName(e.Sel.Name) {
							pos := fset.Position(e.Pos())
							violations = append(violations, pos.String()+": "+exprString(e))
						}
						return false
					}
					return true
				})
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatalf("walk repo: %v", err)
	}

	if len(violations) > 0 {
		t.Errorf("Log calls pass sensitive data directly (%d violation(s)):\n  %s\n"+
			"Use privacy-safe patterns per AGENTS.md: presence indicators (hasX, x != \"\"), "+
			"len(...) counts, indices, or anonymized identifiers.",
			len(violations), strings.Join(violations, "\n  "))
	}
}

// findRepoRoot walks up from the test's working directory until go.mod is found.
func findRepoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("go.mod not found in any parent directory")
		}
		dir = parent
	}
}

// isLogCall reports whether the call is Log(...) or utils.Log(...).
func isLogCall(call *ast.CallExpr) bool {
	switch fn := call.Fun.(type) {
	case *ast.Ident:
		return fn.Name == "Log"
	case *ast.SelectorExpr:
		if pkg, ok := fn.X.(*ast.Ident); ok {
			return pkg.Name == "utils" && fn.Sel.Name == "Log"
		}
	}
	return false
}

// sensitiveNames are identifier/field names (lowercased) that indicate
// sensitive values: identity fields, tokens, and Azure object IDs.
var sensitiveNames = map[string]bool{
	"id":                true,
	"subscriptionid":    true,
	"tenantid":          true,
	"objectid":          true,
	"resourceid":        true,
	"resourcegroupid":   true,
	"subid":             true,
	"rgid":              true,
	"resid":             true,
	"userprincipalname": true,
	"preferredusername": true,
	"displayname":       true,
	"upn":               true,
	"accesstoken":       true,
	"token":             true,
}

// isSensitiveName matches exact sensitive names plus camelCase compounds
// ending in ID/Id (savedSubID, currentTenantId, ...). has*/is* prefixes are
// treated as boolean presence indicators and allowed.
func isSensitiveName(name string) bool {
	lower := strings.ToLower(name)
	if sensitiveNames[lower] {
		return true
	}
	if strings.HasPrefix(lower, "has") || strings.HasPrefix(lower, "is") {
		return false
	}
	if len(name) > 2 && strings.HasSuffix(name, "ID") {
		return true
	}
	// camelCase "Id" suffix preceded by a lowercase letter (subscriptionId)
	if len(name) > 2 && strings.HasSuffix(name, "Id") {
		prev := name[len(name)-3]
		return prev >= 'a' && prev <= 'z'
	}
	return false
}

// exprString renders a selector expression like "sub.ID" for error messages.
func exprString(sel *ast.SelectorExpr) string {
	if base, ok := sel.X.(*ast.Ident); ok {
		return base.Name + "." + sel.Sel.Name
	}
	return sel.Sel.Name
}
