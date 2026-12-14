package property

import "testing"

func TestNormaliseIdentifier(t *testing.T) {
	cases := map[string]string{
		"  12 / 3 ":          "12/3",
		"১২/৩":               "12/3",
		"99z   sample  road": "99Z SAMPLE ROAD",
		"I - 1234":           "I-1234",
		"৯৯৯৯":               "9999",
		"":                   "",
	}
	for in, want := range cases {
		if got := NormaliseIdentifier(in); got != want {
			t.Errorf("NormaliseIdentifier(%q) = %q, want %q", in, got, want)
		}
	}
}
