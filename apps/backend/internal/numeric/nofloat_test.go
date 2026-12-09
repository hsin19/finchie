package numeric_test

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// The backend's own code, from this package's directory; generated code follows the contract checked below.
const root = "../.."

var skipped = []string{"internal/gen", "internal/db/dbq", "internal/web/dist"}

// Every way into a float that an amount could take: the types, parsing, big.Rat's or big.Float's, and pgx's
// NUMERIC as a float.
var floaty = map[string]bool{
	"float32": true, "float64": true,
	"ParseFloat": true, "FormatFloat": true, "AppendFloat": true,
	"Float32": true, "Float64": true, "NewFloat": true, "Float": true, "Float64Value": true,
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
			// A literal such as 0.01 makes a float64 without naming one.
			if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.FLOAT {
				t.Errorf("%s: %s: amounts are decimals, never floats (ADR 0004); write a decimal as a string "+
					"for big.Rat's SetString", fset.Position(lit.Pos()), lit.Value)
			}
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
	var doc yaml.Node
	if err := yaml.Unmarshal(spec, &doc); err != nil {
		t.Fatal(err)
	}
	var walk func(*yaml.Node)
	walk = func(n *yaml.Node) {
		if n.Kind == yaml.MappingNode {
			for i := 0; i+1 < len(n.Content); i += 2 {
				key, value := n.Content[i], n.Content[i+1]
				if floatSchema(key.Value, value) {
					t.Errorf("api/openapi.yaml:%d: %s: use the Decimal schema (a string) for an amount, a rate, or "+
						"a price, and type: integer for a count (ADR 0004)", key.Line, key.Value)
				}
			}
		}
		for _, child := range n.Content {
			walk(child)
		}
	}
	walk(&doc)
}

// floatSchema says whether a schema's key and value make a float: type number (alone or in a list, as
// OpenAPI 3.1 writes a nullable one) or format float or double. A property named type or format is a
// mapping, not a scalar, and is not one.
func floatSchema(key string, value *yaml.Node) bool {
	scalars := []string{value.Value}
	if value.Kind == yaml.SequenceNode {
		scalars = nil
		for _, item := range value.Content {
			scalars = append(scalars, item.Value)
		}
	} else if value.Kind != yaml.ScalarNode {
		return false
	}
	switch key {
	case "type":
		return slices.Contains(scalars, "number")
	case "format":
		return slices.Contains(scalars, "float") || slices.Contains(scalars, "double")
	}
	return false
}
