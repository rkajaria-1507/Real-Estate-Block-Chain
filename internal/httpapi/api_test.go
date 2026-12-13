package httpapi

import "testing"

func TestContentDispositionIsSafe(t *testing.T) {
	for in, want := range map[string]string{
		"deed.pdf":                 `attachment; filename="deed.pdf"; filename*=UTF-8''deed.pdf`,
		`a"b;c.pdf`:                `attachment; filename="ab_c.pdf"; filename*=UTF-8''ab%3Bc.pdf`,
		"../../etc/passwd":         `attachment; filename="passwd"; filename*=UTF-8''passwd`,
		"দলিল.pdf":                 `attachment; filename="____.pdf"; filename*=UTF-8''%E0%A6%A6%E0%A6%B2%E0%A6%BF%E0%A6%B2.pdf`,
		`C:\\Users\\me\\deed.pdf`:  `attachment; filename="deed.pdf"; filename*=UTF-8''deed.pdf`,
		"x\r\nSet-Cookie: a=b.pdf": `attachment; filename="xSet-Cookie: a=b.pdf"; filename*=UTF-8''xSet-Cookie%3A%20a%3Db.pdf`,
	} {
		if got := contentDisposition(in); got != want {
			t.Errorf("contentDisposition(%q)\n got %s\nwant %s", in, got, want)
		}
	}
}
