package notify

import (
	"bytes"
	"context"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"slices"
	"strconv"
	"strings"
	"time"

	"app/engine/network"
	"app/engine/sheet"
)

// longestWait is for how long a service that has too much to do is waited for.
const longestWait = 30 * time.Second

// upload is a file in a form.
type upload struct {
	field, name, kind string
	content           []byte
}

// form writes the fields and the files of a request.
func form(fields map[string]string, files ...upload) (body []byte, kind string, err error) {
	var written bytes.Buffer
	w := multipart.NewWriter(&written)
	for name, value := range fields {
		err = errors.Join(err, w.WriteField(name, value))
	}
	for _, file := range files {
		part, failed := w.CreatePart(textproto.MIMEHeader{
			"Content-Disposition": {multipart.FileContentDisposition(file.field, file.name)}, "Content-Type": {file.kind},
		})
		if failed == nil {
			_, failed = part.Write(file.content)
		}
		err = errors.Join(err, failed)
	}

	err = errors.Join(err, w.Close()) // it writes the end of the form

	return written.Bytes(), w.FormDataContentType(), err
}

// ask makes one request to a service and gives the beginning of its answer, whatever the status
// is. The address and the headers may have secrets, so nothing of them goes in the failure.
func (s *Sender) ask(ctx context.Context, address string, header http.Header, kind string, body []byte) (int, http.Header, []byte, *failure) {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, address, bytes.NewReader(body))
	if err != nil || request.URL.Host == "" {
		return 0, nil, nil, &failure{text: "This channel has no valid address."}
	}
	if header != nil {
		request.Header = header.Clone()
	}
	request.Header.Set("Content-Type", kind)
	response, err := s.client.Do(request)
	if err != nil {
		return 0, nil, nil, &failure{text: explain(err), retry: !errors.Is(err, network.ErrPrivate)}
	}
	defer response.Body.Close()
	answer, err := io.ReadAll(io.LimitReader(response.Body, 64<<10))
	if err != nil && response.StatusCode < 300 {
		return 0, nil, nil, &failure{text: explain(err), retry: true}
	}

	return response.StatusCode, response.Header, answer, nil
}

// refusal is the failure of a status. Why is a word of the service, or empty.
func refusal(status int, why string, after time.Duration) *failure {
	text := "HTTP " + strconv.Itoa(status)
	if why != "" {
		text += ": " + why
	}

	return &failure{text: text, retry: (status == http.StatusTooManyRequests || status >= 500) && after <= longestWait, after: after}
}

// plainWords tells whether what a service answered may be shown: a sentence, with no address and
// nothing to click on.
func plainWords(text string) string {
	if len(text) > 160 || strings.Contains(text, "://") || strings.ContainsFunc(text, func(r rune) bool {
		return r < ' ' || r > '~' || strings.ContainsRune("<>{}\\`", r)
	}) {
		return ""
	}

	return text
}

// inSteps sends what takes more than one request. When the first one arrived the message did, so
// what is lost after it is only told, and nothing that arrived is sent again.
func inSteps(steps []func() *failure) func() *failure {
	next := 0
	var lost *failure

	return func() *failure {
		for ; next < len(steps); next++ {
			failed := steps[next]()
			switch {
			case failed == nil:
				continue
			case next == 0:
				return failed
			}
			lost = &failure{text: "The message arrived without some of its pictures or files: " + failed.text, retry: failed.retry, after: failed.after, arrived: true}
			if failed.retry {
				return lost
			}
		}
		if lost != nil {
			lost.retry = false
		}

		return lost
	}
}

// pictures are the charts of a message, and documents its files, in groups of as many as a
// service takes at once.
func (m Message) pictures(most int) [][]upload {
	var all []upload
	for _, table := range m.Tables {
		if table.Chart != nil && table.Chart.PNG != nil {
			all = append(all, upload{name: sheet.FileName(table.Name, "png"), kind: "image/png", content: table.Chart.PNG})
		}
	}

	return slices.Collect(slices.Chunk(all, most))
}

func (m Message) documents(most int) [][]upload {
	var all []upload
	for _, file := range m.Files {
		all = append(all, upload{name: file.Name, kind: file.Type, content: file.Content})
	}

	return slices.Collect(slices.Chunk(all, most))
}
