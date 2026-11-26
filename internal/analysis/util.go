package analysis

import "strconv"

// Shared small helpers used across the rule engines.

func itoa(n int) string { return strconv.Itoa(n) }

func containsInt(xs []int, v int) bool {
	for _, x := range xs {
		if x == v {
			return true
		}
	}
	return false
}

// appendUniqueInt appends v when it is not already present, mirroring the
// `if value not in list: list.append(value)` idiom the oracle uses for ordered
// de-duplication.
func appendUniqueInt(xs []int, v int) []int {
	if containsInt(xs, v) {
		return xs
	}
	return append(xs, v)
}

// appendUniqueString appends s when it is not already present.
func appendUniqueString(xs []string, s string) []string {
	for _, x := range xs {
		if x == s {
			return xs
		}
	}
	return append(xs, s)
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// plural renders "N <word>" / "N <words>" the way the oracle messages do.
func plural(n int, singular, pluralForm string) string {
	word := pluralForm
	if n == 1 {
		word = singular
	}
	return itoa(n) + " " + word
}
