package jcs

import (
	"encoding/json"
	"testing"
)

func TestCanonicalizeRFC8785(t *testing.T) {
	cases := []struct{ in, want string }{
		// RFC 8785 s3.2.2.2 string escaping; U+2028 and HTML characters stay literal.
		{`{"b":"<x&y>","a":" \u000f\"\\\n"}`, "{\"a\":\" \\u000f\\\"\\\\\\n\",\"b\":\"<x&y>\"}"},
		// Numbers: integral values in any notation canonicalise to the integer.
		{`[1e3, 10.0, -0, 0, 9007199254740991]`, `[1000,10,0,0,9007199254740991]`},
		// RFC 8785 s3.2.3: keys sorted by UTF-16 code units, so U+1F600 (surrogates D83D..)
		// sorts before U+FB33 although its UTF-8 bytes are larger.
		{"{\"דּ\":1,\"\U0001F600\":2,\"a\":3}", "{\"a\":3,\"\U0001F600\":2,\"דּ\":1}"},
		{` { "x" : [ true , false , null , {} , [] ] } `, `{"x":[true,false,null,{},[]]}`},
	}
	for _, c := range cases {
		got, err := Canonicalize([]byte(c.in))
		if err != nil {
			t.Fatalf("%s: %v", c.in, err)
		}
		if string(got) != c.want {
			t.Errorf("Canonicalize(%s) = %s, want %s", c.in, got, c.want)
		}
	}
}

func TestRejects(t *testing.T) {
	for _, in := range []string{`{"a":1,"a":2}`, `1.5`, `9007199254740993`, `{"a":1} x`, "\"\xff\""} {
		if _, err := Canonicalize([]byte(in)); err == nil {
			t.Errorf("%q must be rejected", in)
		}
	}
	if _, err := Marshal(map[string]any{"f": 1.0}); err == nil {
		t.Error("Go floats must be rejected")
	}
}

func TestMarshalMatchesCanonicalize(t *testing.T) {
	v := map[string]any{"n": int64(5), "s": "é", "l": []any{json.Number("2"), true}}
	a, err := Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(v)
	b, err := Canonicalize(raw)
	if err != nil {
		t.Fatal(err)
	}
	if string(a) != string(b) || string(a) != `{"l":[2,true],"n":5,"s":"é"}` {
		t.Fatalf("%s vs %s", a, b)
	}
}
