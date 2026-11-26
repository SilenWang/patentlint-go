package analysis

import (
	"strconv"
	"strings"

	"github.com/SilenWang/patentlint-go/internal/contract"
)

// Builders for CheckItem details/diagnostics. The oracle builds these as
// Python dicts and `_dx(**kwargs)` drops None values, so every helper here
// takes values positionally and skips nils.

// KV is one ordered key/value pair.
type KV struct {
	K string
	V contract.Value
}

// Obj builds an insertion-ordered map, mirroring a Python dict literal.
func Obj(pairs ...KV) *contract.OrderedMap {
	m := contract.NewOrderedMap()
	for _, p := range pairs {
		m.Set(p.K, p.V)
	}
	return m
}

// S is a string value pair.
func S(k, v string) KV { return KV{k, v} }

// I is an int value pair.
func I(k string, v int) KV { return KV{k, int64(v)} }

// I64 is an int64 value pair.
func I64(k string, v int64) KV { return KV{k, v} }

// B is a bool value pair.
func B(k string, v bool) KV { return KV{k, v} }

// V is an arbitrary value pair (nil is dropped by dx).
func V(k string, v contract.Value) KV { return KV{k, v} }

// Ints converts a []int into a JSON array value.
func Ints(xs []int) []contract.Value {
	out := make([]contract.Value, len(xs))
	for i, v := range xs {
		out[i] = int64(v)
	}
	return out
}

// Strs converts a []string into a JSON array value.
func Strs(xs []string) []contract.Value {
	out := make([]contract.Value, len(xs))
	for i, v := range xs {
		out[i] = v
	}
	return out
}

// Objs converts []contract.Value that are objects into an array value.
func Objs(maps []*contract.OrderedMap) []contract.Value {
	out := make([]contract.Value, len(maps))
	for i, v := range maps {
		out[i] = v
	}
	return out
}

// Items wraps child objects as {"items": [...]}, the flagged_phrases shape.
func Items(children ...KV) *contract.OrderedMap {
	items := make([]contract.Value, 0, len(children))
	for _, c := range children {
		items = append(items, Obj(c))
	}
	return Obj(KV{"items", items})
}

// dx builds a diagnostics map, dropping nil values exactly like the oracle's
// `_dx(**kwargs)`.
func dx(pairs ...KV) *contract.OrderedMap {
	m := contract.NewOrderedMap()
	for _, p := range pairs {
		if p.V == nil {
			continue
		}
		m.Set(p.K, p.V)
	}
	return m
}

// pyStr renders a Go slice the way Python's str(list) does: "[1, 2, 3]" for
// ints, "['a', 'b']" for strings. Several oracle messages interpolate lists.
func pyStr(v any) string {
	switch xs := v.(type) {
	case []int:
		parts := make([]string, len(xs))
		for i, n := range xs {
			parts[i] = strconv.Itoa(n)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case []string:
		parts := make([]string, len(xs))
		for i, s := range xs {
			parts[i] = "'" + s + "'"
		}
		return "[" + strings.Join(parts, ", ") + "]"
	}
	return ""
}

// Check is the fluent CheckItem builder. Fields left unset stay nil, which
// serialises as JSON null exactly like an unset pydantic field.
type Check struct {
	item contract.CheckItem
}

// NewCheck starts a check item.
func NewCheck(status, message, messageKey string) *Check {
	return &Check{item: contract.CheckItem{Status: status, Message: message, MessageKey: messageKey}}
}

// Details sets the details paragraph.
func (c *Check) Details(s string) *Check { c.item.Details = &s; return c }

// DetailsKey sets the i18n key for the details paragraph.
func (c *Check) DetailsKey(s string) *Check { c.item.DetailsKey = &s; return c }

// Params sets details_params.
func (c *Check) Params(m *contract.OrderedMap) *Check { c.item.DetailsParams = m; return c }

// Reference sets the legal reference.
func (c *Check) Reference(s string) *Check { c.item.Reference = &s; return c }

// Diag sets the structural diagnostics fingerprint.
func (c *Check) Diag(m *contract.OrderedMap) *Check { c.item.Diagnostics = m; return c }

// DiagIf attaches diagnostics only when cond holds (several emit sites pass
// `_dx(...) if condition else None`).
func (c *Check) DiagIf(cond bool, m *contract.OrderedMap) *Check {
	if cond {
		c.item.Diagnostics = m
	}
	return c
}

// Item returns the built item.
func (c *Check) Item() contract.CheckItem { return c.item }

// Ptr returns a pointer to the built item (handy for slice literals).
func (c *Check) Ptr() contract.CheckItem { return c.item }

// checked is a convenience for the common `[]contract.CheckItem{...}` shape.
func checked(items ...*Check) []contract.CheckItem {
	out := make([]contract.CheckItem, 0, len(items))
	for _, it := range items {
		out = append(out, it.item)
	}
	return out
}
