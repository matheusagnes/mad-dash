// Package studio serves the compiled frontend: the studio, the page that goes inside of
// other sites, and the page of the public links.
package studio

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"os"
	"path"
	"slices"
	"strings"
	"time"

	"go.laravel.com/web"

	"app/access"
)

// The pages, which the frontend builds one by one.
const (
	home     = "index.html"
	embedded = "embed.html"
	tried    = "embed-demo.html" // another site, to try the embed in
	public   = "public.html"
	framed   = "frame.html" // holds the next one
	coded    = "code.html"  // where the code of a card runs
)

// Present says whether directory has a compiled frontend.
func Present(directory string) bool {
	info, err := os.Stat(path.Join(directory, home))

	return err == nil && info.Mode().IsRegular()
}

// Handler answers with the files of directory. An address without a file is a page of the
// studio, which finds its own way in the browser.
func Handler(directory string) web.Handler {
	files := os.DirFS(directory)

	return web.WrapHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		first, _, _ := strings.Cut(name, "/")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		switch {
		case slices.Contains([]string{"api", "scim", "mcp", "oauth", ".well-known"}, first):
			http.NotFound(w, r) // programs call these, and a page would look like an answer
		case strings.HasPrefix(name, "p/"):
			page(w, r, files, public) // it reads the token in the address
		case path.Ext(name) == ".html" && name != home:
			page(w, r, files, name)
		case name != home && file(w, r, files, name):
		case first == "assets":
			http.NotFound(w, r) // of another version
		default:
			page(w, r, files, home)
		}
	}))
}

// page is asked for again each time, because it names the files of its own version. The time
// of the file would not do: going back to an older version would look like nothing changed.
func page(w http.ResponseWriter, r *http.Request, files fs.FS, name string) {
	text, err := fs.ReadFile(files, name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if name == framed || name == coded {
		closed(w.Header(), codePolicy(r, name))
		http.ServeContent(w, r, name, time.Time{}, strings.NewReader(string(text)))
		return
	}
	policy, err := policyOf(r, name)
	if err != nil {
		slog.ErrorContext(r.Context(), "A page was not served.", "error", err)
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Security-Policy", policy)
	if name != home {
		w.Header().Set("Vary", "Referer") // see policyOf
	}
	sum := sha256.Sum256(text)
	w.Header().Set("ETag", `"`+hex.EncodeToString(sum[:16])+`"`)
	w.Header().Set("Cache-Control", "no-cache")
	if name == home {
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")
	}
	http.ServeContent(w, r, name, time.Time{}, strings.NewReader(string(text)))
}

// file serves a file, already compressed when there is such a copy beside it.
func file(w http.ResponseWriter, r *http.Request, files fs.FS, name string) bool {
	content, info := open(files, name)
	if content == nil {
		return false
	}
	defer func() { content.Close() }()

	w.Header().Set("Cache-Control", "no-cache")
	if strings.HasPrefix(name, "assets/") {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable") // the name has a hash
	}
	if kind := mime.TypeByExtension(path.Ext(name)); kind != "" {
		if smaller, _ := open(files, name+".gz"); smaller != nil {
			w.Header().Set("Vary", "Accept-Encoding")
			if access.TakesGzip(r) {
				content.Close()
				content = smaller
				w.Header().Set("Content-Encoding", "gzip")
				w.Header().Set("Content-Type", kind)
			} else {
				smaller.Close()
			}
		}
	}
	http.ServeContent(w, r, name, info.ModTime(), content.(io.ReadSeeker))

	return true
}

func open(files fs.FS, name string) (fs.File, fs.FileInfo) {
	content, err := files.Open(name)
	if err != nil {
		return nil, nil
	}
	if info, err := content.Stat(); err == nil && info.Mode().IsRegular() {
		return content, info
	}
	content.Close()

	return nil, nil
}
