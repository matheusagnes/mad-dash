package access

import (
	"bytes"
	"compress/gzip"
	"net/http"
	"strings"

	"go.laravel.com/web"
)

// worthCompressing is about what fits in one packet.
const worthCompressing = 1400

// Compressed makes long answers smaller for who takes gzip. Files and streams, which have
// no body here, stay as they are.
type Compressed struct{}

func (Compressed) Handle(r *web.Request, next web.Next) *web.Response {
	response := next(r)
	if len(response.Body) < worthCompressing || response.Header.Get("Content-Encoding") != "" || !TakesGzip(r.Request) {
		return response
	}
	var smaller bytes.Buffer
	writer := gzip.NewWriter(&smaller)
	if _, err := writer.Write(response.Body); err != nil {
		return response
	}
	if err := writer.Close(); err != nil {
		return response
	}
	response.Body = smaller.Bytes()
	response.Header.Add("Vary", "Accept-Encoding")

	return response.WithHeader("Content-Encoding", "gzip")
}

// TakesGzip says whether the client can read gzip.
func TakesGzip(r *http.Request) bool {
	for accepted := range strings.SplitSeq(r.Header.Get("Accept-Encoding"), ",") {
		name, quality, _ := strings.Cut(accepted, ";")
		if strings.TrimSpace(name) == "gzip" {
			return !strings.HasPrefix(strings.ReplaceAll(quality, " ", ""), "q=0") || strings.Trim(quality, " q=0.") != ""
		}
	}

	return false
}
