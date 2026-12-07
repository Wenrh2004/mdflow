package all_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestStreamHelperDeclaredOnce locks the fix for the copied helper in
// 7d989d6. package all and package all_test each grew a func stream, and the
// two could drift. Keep the single declaration in all/internal/chunkstream.
func TestStreamHelperDeclaredOnce(t *testing.T) {
	var found []string
	err := filepath.WalkDir(".", func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") {
			return nil
		}
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv != nil || fn.Name == nil {
				continue
			}
			if strings.EqualFold(fn.Name.Name, "stream") {
				found = append(found, path)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(found) != 1 {
		t.Fatalf("stream helper declared %d times (%s); keep the single copy in all/internal/chunkstream so package all and package all_test do not drift", len(found), strings.Join(found, ", "))
	}
}
