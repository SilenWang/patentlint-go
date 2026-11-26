// Package jsonenc implements a byte-exact JSON writer that matches the
// serialization rules of pydantic 2.10.5 (serde_json) as observed in the
// frozen PatentLint oracle.
//
// The standard library encoder cannot be used directly:
//   - encoding/json escapes <, >, & by default and, even with
//     SetEscapeHTML(false), still escapes U+2028 and U+2029.
//   - encoding/json sorts map keys; the contract requires insertion order.
//   - encoding/json formats floats with Go's shortest-repr rules, which
//     differ from Python's repr (exponent sign, zero padding, .0 suffix).
//
// Encoder writes directly into a buffer with no reflection and no map
// iteration, so the output is deterministic for a given call sequence.
package jsonenc

import (
	"bytes"
	"math"
	"strconv"
	"unicode/utf8"
)

// Encoder accumulates JSON text in insertion order.
type Encoder struct {
	buf      bytes.Buffer
	first    []bool // per nesting level: whether the next value needs a comma
	afterKey bool   // a value must follow this key without a leading comma
}

// New returns an empty encoder.
func New() *Encoder { return &Encoder{} }

// Bytes returns the encoded bytes. The encoder must not be reused after
// calling Bytes.
func (e *Encoder) Bytes() []byte { return e.buf.Bytes() }

// Text returns the encoded text. Use String(v) to append a JSON string.
func (e *Encoder) Text() string { return e.buf.String() }

func (e *Encoder) begin() {
	if e.afterKey {
		e.afterKey = false
		return
	}
	if n := len(e.first); n > 0 {
		if e.first[n-1] {
			e.first[n-1] = false
		} else {
			e.buf.WriteByte(',')
		}
	}
}

func (e *Encoder) push() { e.first = append(e.first, true) }

func (e *Encoder) pop() { e.first = e.first[:len(e.first)-1] }

// BeginObject opens an object. Null objects are represented by the caller
// deciding not to open one at all.
func (e *Encoder) BeginObject() {
	e.begin()
	e.buf.WriteByte('{')
	e.push()
}

// EndObject closes the current object.
func (e *Encoder) EndObject() {
	e.buf.WriteByte('}')
	e.pop()
}

// BeginArray opens an array.
func (e *Encoder) BeginArray() {
	e.begin()
	e.buf.WriteByte('[')
	e.push()
}

// EndArray closes the current array.
func (e *Encoder) EndArray() {
	e.buf.WriteByte(']')
	e.pop()
}

// Key writes an object key. It must be followed by exactly one value.
func (e *Encoder) Key(k string) {
	e.begin()
	e.writeString(k)
	e.buf.WriteByte(':')
	e.afterKey = true
}

// String writes a JSON string value.
func (e *Encoder) String(s string) {
	e.begin()
	e.writeString(s)
}

// Null writes the JSON null literal.
func (e *Encoder) Null() {
	e.begin()
	e.buf.WriteString("null")
}

// Bool writes true or false.
func (e *Encoder) Bool(v bool) {
	e.begin()
	if v {
		e.buf.WriteString("true")
	} else {
		e.buf.WriteString("false")
	}
}

// Int writes a signed integer.
func (e *Encoder) Int(v int64) {
	e.begin()
	e.buf.WriteString(strconv.FormatInt(v, 10))
}

// Float writes a float using Python repr semantics (see FormatPyFloat).
// pydantic 2.10.5 serializes non-finite floats as JSON null, so NaN and
// ±Inf become null rather than the non-standard "NaN"/"Infinity" literals.
func (e *Encoder) Float(v float64) {
	e.begin()
	if math.IsNaN(v) || math.IsInf(v, 0) {
		e.buf.WriteString("null")
		return
	}
	e.buf.WriteString(FormatPyFloat(v))
}

// Raw writes pre-encoded JSON without escaping.
func (e *Encoder) Raw(b []byte) {
	e.begin()
	e.buf.Write(b)
}

// writeString escapes s the way serde_json does: control characters are
// escaped, but <, >, &, U+2028 and U+2029 are emitted literally.
func (e *Encoder) writeString(s string) {
	const hex = "0123456789abcdef"
	e.buf.WriteByte('"')
	for i := 0; i < len(s); {
		c := s[i]
		if c < utf8.RuneSelf {
			switch c {
			case '"':
				e.buf.WriteString(`\"`)
			case '\\':
				e.buf.WriteString(`\\`)
			case '\n':
				e.buf.WriteString(`\n`)
			case '\r':
				e.buf.WriteString(`\r`)
			case '\t':
				e.buf.WriteString(`\t`)
			case '\b':
				e.buf.WriteString(`\b`)
			case '\f':
				e.buf.WriteString(`\f`)
			default:
				if c < 0x20 {
					e.buf.WriteString(`\u00`)
					e.buf.WriteByte(hex[c>>4])
					e.buf.WriteByte(hex[c&0xf])
				} else {
					e.buf.WriteByte(c)
				}
			}
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size == 1 {
			// Invalid UTF-8: serde_json refuses to serialize, but a lossy
			// replacement is safer than splitting the byte sequence.
			e.buf.WriteString(`\ufffd`)
			i += size
			continue
		}
		e.buf.WriteString(s[i : i+size])
		i += size
	}
	e.buf.WriteByte('"')
}

// FormatPyFloat renders v using the rules of CPython's repr() as filtered
// through pydantic 2.10.5:
//
//   - shortest round-trip digit string;
//   - fixed notation while the decimal exponent is in [-5, 15], otherwise
//     scientific notation;
//   - integral values in fixed notation get a ".0" suffix;
//   - the exponent has no "+" sign and no zero padding.
//
// Examples: 20.0 → "20.0", 1e-6 → "1e-6", 1e15 → "1000000000000000.0",
// 1e16 → "1e16", 0.0001 → "0.0001", 1.5e-7 → "1.5e-7".
func FormatPyFloat(v float64) string {
	if math.IsInf(v, 1) {
		return "Infinity"
	}
	if math.IsInf(v, -1) {
		return "-Infinity"
	}
	if math.IsNaN(v) {
		return "NaN"
	}

	// Shortest scientific form, e.g. "-1.234e-06".
	neg := false
	if math.Signbit(v) {
		neg = true
		v = -v
	}
	eRepr := strconv.FormatFloat(v, 'e', -1, 64)

	// Split mantissa and exponent.
	var mant, expStr string
	for i := 0; i < len(eRepr); i++ {
		if eRepr[i] == 'e' {
			mant = eRepr[:i]
			expStr = eRepr[i+1:]
			break
		}
	}
	exp, _ := strconv.Atoi(expStr)
	digits := make([]byte, 0, len(mant))
	for i := 0; i < len(mant); i++ {
		if mant[i] != '.' {
			digits = append(digits, mant[i])
		}
	}
	for len(digits) > 1 && digits[len(digits)-1] == '0' {
		digits = digits[:len(digits)-1]
	}

	decpt := exp + 1 // position of the decimal point relative to digits[0]

	var out bytes.Buffer
	if neg {
		out.WriteByte('-')
	}

	if decpt < -4 || decpt > 16 {
		// Scientific notation: d[.dddd]e<exp>
		out.WriteByte(digits[0])
		if len(digits) > 1 {
			out.WriteByte('.')
			out.Write(digits[1:])
		}
		out.WriteByte('e')
		expVal := decpt - 1
		if expVal < 0 {
			out.WriteByte('-')
			expVal = -expVal
		}
		out.WriteString(strconv.Itoa(expVal))
	} else if decpt <= 0 {
		// 0.000ddd
		out.WriteString("0.")
		for i := 0; i < -decpt; i++ {
			out.WriteByte('0')
		}
		out.Write(digits)
	} else if decpt >= len(digits) {
		// dddd000.0
		out.Write(digits)
		for i := 0; i < decpt-len(digits); i++ {
			out.WriteByte('0')
		}
		out.WriteString(".0")
	} else {
		out.Write(digits[:decpt])
		out.WriteByte('.')
		out.Write(digits[decpt:])
	}
	return out.String()
}
