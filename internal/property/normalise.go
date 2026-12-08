package property

import "strings"

// NormaliseIdentifier makes identifier values comparable across sources:
// Bengali digits become ASCII, letters are upper-cased, runs of whitespace
// collapse to one space, and spaces around '/' and '-' are dropped, so
// "১২ / ৩" and "12/3" compare equal.
func NormaliseIdentifier(raw string) string {
	mapped := strings.Map(func(r rune) rune {
		if r >= '০' && r <= '৯' { // U+09E6..U+09EF
			return '0' + (r - '০')
		}
		return r
	}, raw)
	s := strings.Join(strings.Fields(mapped), " ")
	for _, sep := range []string{"/", "-"} {
		s = strings.ReplaceAll(s, " "+sep, sep)
		s = strings.ReplaceAll(s, sep+" ", sep)
	}
	return strings.ToUpper(s)
}
