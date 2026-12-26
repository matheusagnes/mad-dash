package document

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"time"
)

// ErrConverter is for a document that the converter did not take, or when it does not answer.
var ErrConverter = errors.New("document: the converter failed")

// Converter asks a Gotenberg for the PDF of a document. It is another container, of who runs the
// installation, because the program that reads these files is large and they come from people.
type Converter struct {
	address string
	client  *http.Client
}

// NewConverter gives nil without an address.
func NewConverter(address string) *Converter {
	if address == "" {
		return nil
	}

	return &Converter{address, &http.Client{
		Timeout:       2 * time.Minute,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// PDF writes the document as one, up to so many bytes.
func (c *Converter) PDF(ctx context.Context, word io.Reader, to io.Writer, limit int64) error {
	body, writer := io.Pipe()
	form := multipart.NewWriter(writer)
	go func() {
		// The name says what it is. The one of the template stays here.
		part, err := form.CreateFormFile("files", "document.docx")
		if err == nil {
			_, err = io.Copy(part, word)
		}
		writer.CloseWithError(errors.Join(err, form.Close()))
	}()
	defer body.Close()
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.address+"/forms/libreoffice/convert", body)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrConverter, err)
	}
	request.Header.Set("Content-Type", form.FormDataContentType())
	answer, err := c.client.Do(request)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}

		return fmt.Errorf("%w: %w", ErrConverter, err)
	}
	defer answer.Body.Close()
	if answer.StatusCode != http.StatusOK || answer.Header.Get("Content-Type") != "application/pdf" {
		return fmt.Errorf("%w: status %d, %q", ErrConverter, answer.StatusCode, answer.Header.Get("Content-Type"))
	}
	written, err := io.Copy(to, io.LimitReader(answer.Body, limit+1))
	switch {
	case err != nil:
		return fmt.Errorf("%w: %w", ErrConverter, err)
	case written > limit:
		return ErrTooLarge
	}

	return nil
}
