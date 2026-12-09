// Package numeric converts between exact rationals, as the domain computes with them, and NUMERIC values,
// as Postgres stores them (ADR 0004). No amount ever passes through a float.
package numeric

import (
	"fmt"
	"math/big"
	"strings"

	"github.com/jackc/pgx/v5/pgtype"
)

// maxPlaces bounds the search for a decimal's places; anything read from a decimal has far fewer.
const maxPlaces = 40

// FromRat writes r with all its digits. It is for values read from decimals, in plain or exponent
// notation (a NUMERIC parses neither 4.0260888e-7 nor a fraction), and for their sums and products,
// which are decimals too; anything else, such as a third, is an error.
func FromRat(r *big.Rat) (pgtype.Numeric, error) {
	n, exact := places(r)
	if !exact {
		return pgtype.Numeric{}, fmt.Errorf("%s is no decimal", r.String())
	}
	var number pgtype.Numeric
	if err := number.Scan(r.FloatString(n)); err != nil {
		return pgtype.Numeric{}, fmt.Errorf("numeric %s: %w", r.String(), err)
	}
	return number, nil
}

// ToRat reads a NUMERIC exactly; nil for NULL. A stored amount is always finite (ingest refuses NaN and
// infinities), so anything that does not read is NULL too.
func ToRat(n pgtype.Numeric) *big.Rat {
	if !n.Valid || n.NaN || n.InfinityModifier != pgtype.Finite || n.Int == nil {
		return nil
	}
	if n.Exp >= 0 {
		return new(big.Rat).SetInt(scaled(n, 0))
	}
	return new(big.Rat).SetFrac(n.Int, pow10(-n.Exp))
}

// String renders a NUMERIC exactly as Postgres stores it ("780.00", "-6553"); empty for NULL.
func String(n pgtype.Numeric) string {
	value, err := n.Value()
	if err != nil || value == nil {
		return ""
	}
	s, _ := value.(string)
	return s
}

// Add adds exactly, keeping the finer of the two scales ("1.5" + "2.25" = "3.75"); NULL adds nothing.
func Add(a, b pgtype.Numeric) pgtype.Numeric {
	if !b.Valid {
		return a
	}
	if !a.Valid {
		return b
	}
	exp := min(a.Exp, b.Exp)
	return pgtype.Numeric{Int: new(big.Int).Add(scaled(a, exp), scaled(b, exp)), Exp: exp, Valid: true}
}

// Zero is the NUMERIC 0.
func Zero() pgtype.Numeric { return pgtype.Numeric{Int: big.NewInt(0), Valid: true} }

// FromText reads a decimal as a source prints it, keeping its places ("8.00" stays 8.00), in plain or
// exponent notation; NaN and infinities are no decimal.
func FromText(text string) (pgtype.Numeric, error) {
	var n pgtype.Numeric
	if err := n.Scan(strings.TrimSpace(text)); err == nil && n.Valid && !n.NaN && n.InfinityModifier == pgtype.Finite {
		return n, nil
	}
	r, ok := new(big.Rat).SetString(strings.TrimSpace(text))
	if !ok {
		return pgtype.Numeric{}, fmt.Errorf("%q is no decimal", text)
	}
	return FromRat(r)
}

// Exact renders a decimal with the places it needs and no more ("100", "-0.5").
func Exact(r *big.Rat) string {
	n, _ := places(r)
	return r.FloatString(n)
}

// Cents renders r rounded to two places, as worth and cost are shown.
func Cents(r *big.Rat) string { return r.FloatString(2) }

// places is how many decimal places r needs, up to maxPlaces; not exact when that is too few.
func places(r *big.Rat) (n int, exact bool) {
	for scaled := new(big.Rat).Set(r); !scaled.IsInt(); n++ {
		if n == maxPlaces {
			return n, false
		}
		scaled.Mul(scaled, big.NewRat(10, 1))
	}
	return n, true
}

// scaled returns n's digits as an integer count of 10^exp, for exp <= n.Exp.
func scaled(n pgtype.Numeric, exp int32) *big.Int {
	return new(big.Int).Mul(n.Int, pow10(n.Exp-exp))
}

func pow10(exp int32) *big.Int {
	return new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(exp)), nil)
}
