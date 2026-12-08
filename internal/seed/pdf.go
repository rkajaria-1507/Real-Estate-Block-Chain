package seed

import (
	"bytes"
	"fmt"
	"strings"
)

// samplePDF builds a small, valid one-page PDF with the given lines. Used only
// for demo data so the document bank has real files to open.
func samplePDF(title string, lines []string) []byte {
	var content bytes.Buffer
	content.WriteString("BT /F1 16 Tf 56 780 Td (" + esc(title) + ") Tj ET\n")
	content.WriteString("BT /F1 9 Tf 56 760 Td (SAMPLE DOCUMENT - FICTIONAL DATA FOR A SOFTWARE PROTOTYPE - NOT A REAL RECORD) Tj ET\n")
	y := 730
	for _, l := range lines {
		content.WriteString(fmt.Sprintf("BT /F1 11 Tf 56 %d Td (%s) Tj ET\n", y, esc(l)))
		y -= 18
	}
	objs := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", content.Len(), content.String()),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
	}
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objs))
	for i, o := range objs {
		offsets[i] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for _, off := range offsets {
		fmt.Fprintf(&b, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, xref)
	return b.Bytes()
}

func esc(s string) string {
	return strings.NewReplacer(`\`, `\\`, "(", `\(`, ")", `\)`).Replace(s)
}
