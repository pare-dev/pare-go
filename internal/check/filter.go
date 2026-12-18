package check

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path"
	"path/filepath"
	"strings"
)

// IsGoSourceFile reports whether p has a .go extension and should be passed to
// the Go AST parser. Non-Go files (.tmpl, .md, .yaml, go.mod, pare.toml, etc.)
// return false.
func IsGoSourceFile(p string) bool {
	return strings.HasSuffix(p, ".go")
}

// IsExcluded reports whether relPath matches any pattern in excludes.
// Patterns may be directory prefixes (e.g. "vendor" or "vendor/"), exact paths,
// or path.Match globs matched against the full path or base name.
func IsExcluded(relPath string, excludes []string) bool {
	norm := filepath.ToSlash(relPath)
	base := path.Base(norm)
	for _, pat := range excludes {
		p := strings.TrimSuffix(filepath.ToSlash(pat), "/")
		if norm == p || strings.HasPrefix(norm, p+"/") {
			return true
		}
		if ok, _ := path.Match(p, norm); ok {
			return true
		}
		if ok, _ := path.Match(p, base); ok {
			return true
		}
	}
	return false
}

// CollectGoFiles walks root and returns slash-normalized relative paths of all
// non-excluded .go files. Non-.go files (such as .tmpl, .md, .yaml, go.mod,
// pare.toml, baseline files, and coverage.json) are ignored without error.
func CollectGoFiles(root string, excludes []string) ([]string, error) {
	var files []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		if rel == "." {
			return nil
		}
		if d.IsDir() {
			if d.Name() == ".git" || IsExcluded(rel, excludes) {
				return filepath.SkipDir
			}
			return nil
		}
		if !IsGoSourceFile(rel) || IsExcluded(rel, excludes) {
			return nil
		}
		files = append(files, rel)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return files, nil
}

// ParseGoFile parses a .go file into an AST, rejecting non-.go paths so
// templates or config files are never fed to go/parser.
func ParseGoFile(fset *token.FileSet, filename string, src []byte) (*ast.File, error) {
	if !IsGoSourceFile(filename) {
		return nil, fmt.Errorf("not a Go source file: %s", filename)
	}
	return parser.ParseFile(fset, filename, src, parser.ParseComments)
}

// HasEmbedDirective reports whether file contains any //go:embed directive.
// Embedded data and string literals are treated as opaque constants.
func HasEmbedDirective(file *ast.File) bool {
	for _, cg := range file.Comments {
		for _, c := range cg.List {
			if strings.HasPrefix(c.Text, "//go:embed ") {
				return true
			}
		}
	}
	return false
}
