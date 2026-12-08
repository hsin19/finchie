package numeric_test

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The backend's own code, from this package's directory; generated code follows the contract checked below.
const root = "../.."

var skipped = []string{"internal/gen", "internal/db/dbq", "internal/web/dist"}

// Every way into a float that an amount could take: the types, parsing, and big.Rat's or big.Float's.
var floaty = map[string]bool{
	"float32": true, "float64": true,
	"ParseFloat": true, "FormatFloat": true, "AppendFloat": true,
	"Float32": true, "Float64": true, "NewFloat": true, "Float": true,
}

// Amounts are decimals with their currency (ADR 0004): a float rounds them, and nothing in the backend
// needs one. Compute with *big.Rat (exact) and store through this package as NUMERIC; render with
// Exact or Cents. A JSON number from an exchange is read with json.Decoder.UseNumber.
func TestNoFloatsInTheBackend(t *testing.T) {
	fset := token.NewFileSet()
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		for _, skip := range skipped {
			if rel == skip {
				return filepath.SkipDir
			}
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, ".gen.go") {
			return nil
		}
		file, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return fmt.Errorf("parse %s: %w", path, err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok && floaty[id.Name] {
				t.Errorf("%s: %s: amounts are decimals, never floats (ADR 0004); compute with *big.Rat and "+
					"store through internal/numeric", fset.Position(id.Pos()), id.Name)
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// A number in the contract becomes a float in the generated Go and TypeScript, so amounts, rates, and
// prices are the Decimal schema, a string, and counts are integers.
func TestTheContractHasNoFloats(t *testing.T) {
	spec, err := os.ReadFile(filepath.Join(root, "api", "openapi.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	for i, line := range strings.Split(string(spec), "\n") {
		if regexp.MustCompile(`\btype:\s*"?number\b|\bformat:\s*"?(float|double)\b`).MatchString(line) {
			t.Errorf("api/openapi.yaml:%d: %s: use the Decimal schema (a string) for an amount, a rate, or a "+
				"price, and type: integer for a count (ADR 0004)", i+1, strings.TrimSpace(line))
		}
	}
}
