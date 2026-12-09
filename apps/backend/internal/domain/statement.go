package domain

import (
	"slices"
	"strings"
)

// StatementKind is the kind of a statement, by what it reports (ADR 0021): a card bill, else a
// securities statement when it reports a brokerage account, else a deposit statement.
func StatementKind(cardBill bool, accounts ...AccountKind) AccountKind {
	switch {
	case cardBill:
		return CreditCard
	case slices.Contains(accounts, Securities):
		return Securities
	default:
		return Deposit
	}
}

// AccountNumbers keys the accounts a statement reports by their numbers: sorted, each once, joined by
// commas. A bank's card and points accounts have no number, being its only ones of their kind. With its
// institution, kind, period start, and closing date, it is what makes two statements the same one (ADR
// 0013), such as an e-mail and the same one forwarded.
func AccountNumbers(numbers ...string) string {
	kept := slices.DeleteFunc(slices.Clone(numbers), func(n string) bool { return n == "" })
	slices.Sort(kept)
	return strings.Join(slices.Compact(kept), ",")
}
