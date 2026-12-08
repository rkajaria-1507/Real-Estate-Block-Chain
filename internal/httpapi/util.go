package httpapi

import (
	"encoding/hex"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/apperr"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/documents"
)

func hexs(b [32]byte) string { return hex.EncodeToString(b[:]) }

// SourcedFromMultipart parses a staff upload of a platform-obtained record.
// Shared with the web handlers. The caller must Close nothing: the multipart
// file stays open until the request ends, which is when net/http cleans up.
func SourcedFromMultipart(r *http.Request, maxUpload int64, unitID uuid.UUID) (*documents.SourcedInput, error) {
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		return nil, uploadErr(err)
	}
	f, hdr, err := r.FormFile("file")
	if err != nil {
		return nil, apperr.Invalid("attach the document file")
	}
	asOf, err := parseDate(r.FormValue("recordAsOf"))
	if err != nil {
		return nil, err
	}
	in := &documents.SourcedInput{
		PropertyUnitID:  unitID,
		SourceSystem:    r.FormValue("sourceSystem"),
		Title:           r.FormValue("title"),
		RetrievalMethod: r.FormValue("retrievalMethod"),
		SourceRecordRef: strings.TrimSpace(r.FormValue("sourceRecordRef")),
		RecordAsOf:      asOf,
		Filename:        hdr.Filename,
		Body:            f,
	}
	if v := r.FormValue("searchRequestId"); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			return nil, apperr.Invalid("bad search request id")
		}
		in.SearchRequestID = &id
	}
	return in, nil
}
