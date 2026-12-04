package architecture

import (
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

var sharedCorePlanes = []string{
	"internal/evidence",
	"internal/context",
	"internal/learning",
	"internal/authority",
	"internal/execution",
}

var platformOnlyImports = []string{
	"syscall",
	"golang.org/x/sys/windows",
	"golang.org/x/sys/unix",
	"github.com/Microsoft/go-winio",
	"github.com/DarthCeltic/brain-housing-group/internal/platform/windowsisolation",
}

func TestSharedCorePlanesDoNotImportPlatformImplementations(t *testing.T) {
	_, sourceFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller(0) failed to locate the architecture test source")
	}
	root := filepath.Clean(filepath.Join(filepath.Dir(sourceFile), "..", "..", ".."))
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		t.Fatalf("repository root %q has no go.mod: %v", root, err)
	}

	for _, plane := range sharedCorePlanes {
		planeRoot := filepath.Join(root, filepath.FromSlash(plane))
		err := filepath.WalkDir(planeRoot, func(path string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if entry.IsDir() || filepath.Ext(path) != ".go" {
				return nil
			}

			file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
			if err != nil {
				return err
			}
			for _, importSpec := range file.Imports {
				importPath, err := strconv.Unquote(importSpec.Path.Value)
				if err != nil {
					return err
				}
				if isPlatformOnlyImport(importPath) {
					relativePath, relErr := filepath.Rel(root, path)
					if relErr != nil {
						return relErr
					}
					t.Errorf("%s imports platform implementation %q; keep OS-specific code behind internal/platform adapters", filepath.ToSlash(relativePath), importPath)
				}
			}
			return nil
		})
		if err != nil {
			t.Errorf("scan shared-core plane %s: %v", plane, err)
		}
	}
}

func isPlatformOnlyImport(importPath string) bool {
	for _, platformOnly := range platformOnlyImports {
		if importPath == platformOnly || strings.HasPrefix(importPath, platformOnly+"/") {
			return true
		}
	}
	return false
}
