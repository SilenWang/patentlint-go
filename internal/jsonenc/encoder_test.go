package jsonenc

import (
	"math"
	"testing"
)

func TestFormatPyFloat(t *testing.T) {
	// Expected values were produced by pydantic 2.10.5 (CPython 3.12.7) with
	// `json.model_dump_json()`; see scripts/oracle-refresh.sh and
	// oracle/expected/float_probes.json. Do not edit them by hand.
	cases := []struct {
		in   float64
		want string
	}{
		{0.0, "0.0"},
		{math.Copysign(0, -1), "-0.0"},
		{1.0, "1.0"},
		{20.0, "20.0"},
		{0.1, "0.1"},
		{0.0001, "0.0001"},
		{0.00001, "0.00001"},
		{1e-6, "1e-6"},
		{1.5e-7, "1.5e-7"},
		{1e15, "1000000000000000.0"},
		{1e16, "1e16"},
		{1.2345678901234567, "1.2345678901234567"},
		{9999999999999999.0, "1e16"},
		{123456789012345.0, "123456789012345.0"},
		{math.MaxFloat64, "1.7976931348623157e308"},
		{5e-324, "5e-324"},
		{2.2250738585072014e-308, "2.2250738585072014e-308"},
		{100.0, "100.0"},
		{0.5, "0.5"},
		{3.141592653589793, "3.141592653589793"},
	}
	for _, c := range cases {
		if got := FormatPyFloat(c.in); got != c.want {
			t.Errorf("FormatPyFloat(%v) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestEncoderNonFiniteIsNull(t *testing.T) {
	for _, v := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		e := New()
		e.Float(v)
		if got := e.Text(); got != "null" {
			t.Errorf("Float(%v) = %q, want null", v, got)
		}
	}
}

func TestEncoderStringEscaping(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"a<b>c&d", `"a<b>c&d"`},
		{"u2028:\u2028 u2029:\u2029", "\"u2028:\u2028 u2029:\u2029\""},
		{"tab\there", `"tab\there"`},
		{"nl\nhere", `"nl\nhere"`},
		{"ctrl:\x01\x1f", `"ctrl:\u0001\u001f"`},
		{"quote\"back\\slash", `"quote\"back\\slash"`},
		{"emoji:\U0001F600", "\"emoji:\U0001F600\""},
		{"\x7f", "\"\x7f\""},
		{"bs\bff\fcr\r", `"bs\bff\fcr\r"`},
	}
	for _, c := range cases {
		e := New()
		e.String(c.in)
		if got := e.Text(); got != c.want {
			t.Errorf("String(%q) = %s, want %s", c.in, got, c.want)
		}
	}
}

func TestEncoderOrderedObject(t *testing.T) {
	e := New()
	e.BeginObject()
	e.Key("b")
	e.Int(1)
	e.Key("a")
	e.String("x")
	e.Key("n")
	e.Null()
	e.EndObject()
	if got, want := e.Text(), `{"b":1,"a":"x","n":null}`; got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
}

func TestEncoderNested(t *testing.T) {
	e := New()
	e.BeginObject()
	e.Key("xs")
	e.BeginArray()
	for i := 0; i < 3; i++ {
		e.Int(int64(i))
	}
	e.EndArray()
	e.Key("y")
	e.BeginObject()
	e.EndObject()
	e.Key("z")
	e.BeginArray()
	e.EndArray()
	e.EndObject()
	if got, want := e.Text(), `{"xs":[0,1,2],"y":{},"z":[]}`; got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
}
