package blob

import (
	"bytes"
	"net/http"
)

// sniff decides the media type from the bytes. The client's Content-Type and
// file extension are never trusted: a renamed HTML file must not be served
// back later as something a browser will render.
func sniff(b []byte) string {
	switch {
	case bytes.HasPrefix(b, []byte("%PDF-")):
		return "application/pdf"
	case bytes.HasPrefix(b, []byte("II*\x00")), bytes.HasPrefix(b, []byte("MM\x00*")):
		return "image/tiff"
	}
	return http.DetectContentType(b)
}
