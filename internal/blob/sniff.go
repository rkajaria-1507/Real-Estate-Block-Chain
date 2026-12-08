package blob

import (
	"bytes"
	"net/http"
)

// sniff decides the media type from the bytes. The client's Content-Type and
// file extension are never trusted: a renamed HTML file must not be served
// back later as something a browser will render.
func sniff(b []byte) string {
	if bytes.HasPrefix(b, []byte("%PDF-")) {
		return "application/pdf"
	}
	return http.DetectContentType(b)
}
