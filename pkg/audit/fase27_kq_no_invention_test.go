package audit_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var exeAddrRe = regexp.MustCompile(`exe:\s*0x[0-9A-Fa-f]{6,8}`)

// TestFase27_KQ_NoInvention verifica la regla anti-invención de la Sub-fase 27E-3:
//  1. Toda constante numérica/default/tiempo declarada en pkg/server/world/kq*.go y
//     pkg/server/zone/kq_*.go debe estar respaldada por un comentario `// exe: 0x...`
//     (en la propia línea, comentario de doc del spec, o encabezado del bloque const).
//  2. No deben existir hacks legacy inventados (`p_KingdomQuest_Set`, `if kqID == 0 { kqID = 1 }`).
func TestFase27_KQ_NoInvention(t *testing.T) {
	root := filepath.Join("..", "..")
	targets := []string{
		filepath.Join(root, "pkg", "server", "world", "kq_manager.go"),
		filepath.Join(root, "pkg", "server", "world", "kq_handlers.go"),
		filepath.Join(root, "pkg", "server", "zone", "kq_zone.go"),
		filepath.Join(root, "pkg", "server", "zone", "kq_rewards_lua.go"),
	}

	forbiddenPatterns := []struct {
		label string
		re    *regexp.Regexp
	}{
		{"legacy p_KingdomQuest_Set call", regexp.MustCompile(`p_KingdomQuest_Set\s*\(`)},
		{"legacy kqID == 0 -> 1 hack", regexp.MustCompile(`if\s+kqID\s*==\s*0\s*\{\s*kqID\s*=\s*1`)},
	}

	fset := token.NewFileSet()
	for _, path := range targets {
		rawBytes, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("failed reading %s: %v", path, err)
		}
		src := string(rawBytes)
		lines := strings.Split(src, "\n")

		for _, fp := range forbiddenPatterns {
			if fp.re.MatchString(src) {
				t.Errorf("%s: forbidden invented pattern detected (%s)", path, fp.label)
			}
		}

		file, err := parser.ParseFile(fset, path, rawBytes, parser.ParseComments)
		if err != nil {
			t.Fatalf("failed parsing %s: %v", path, err)
		}

		for _, decl := range file.Decls {
			gd, ok := decl.(*ast.GenDecl)
			if !ok || gd.Tok != token.CONST {
				continue
			}
			blockHasExe := gd.Doc != nil && exeAddrRe.MatchString(gd.Doc.Text())
			for _, spec := range gd.Specs {
				vs, ok := spec.(*ast.ValueSpec)
				if !ok {
					continue
				}
				for i, name := range vs.Names {
					pos := fset.Position(name.Pos())
					lineIdx := pos.Line - 1
					lineText := ""
					if lineIdx >= 0 && lineIdx < len(lines) {
						lineText = lines[lineIdx]
					}
					specHasExe := blockHasExe ||
						exeAddrRe.MatchString(lineText) ||
						(vs.Comment != nil && exeAddrRe.MatchString(vs.Comment.Text())) ||
						(vs.Doc != nil && exeAddrRe.MatchString(vs.Doc.Text()))

					// Revisar línea inmediatamente anterior como comentario de contexto del spec
					if !specHasExe && lineIdx > 0 && exeAddrRe.MatchString(lines[lineIdx-1]) {
						specHasExe = true
					}
					// También aceptar si el valor es string puro sin comentario de tiempo/número
					isNumeric := true
					if i < len(vs.Values) {
						if bl, ok := vs.Values[i].(*ast.BasicLit); ok && bl.Kind == token.STRING {
							isNumeric = false
						}
					}
					if isNumeric && !specHasExe {
						t.Errorf("%s:%d: const %s lacks backing `// exe: 0x...` address", path, pos.Line, name.Name)
					}
				}
			}
		}
	}
}
