package modelcode

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"path"
	"slices"
	"strings"
	"time"

	"app/engine/failure"
)

const (
	folder    = "models"
	indexFile = "index.yaml"

	maxFiles = 500
	maxTotal = 8 << 20
)

// Files are the texts of a set of models, by path: index.yaml and models/<slug>.yaml.
type Files map[string]string

// ReadFolder takes the model files at the root and in models/, and leaves the rest of a
// repository alone.
func ReadFolder(from fs.FS) (Files, error) {
	files := Files{}
	total := 0
	for _, pattern := range []string{"*", folder + "/*"} {
		names, err := fs.Glob(from, pattern)
		if err != nil {
			return nil, err
		}
		for _, name := range names {
			if !isModelFile(name) {
				continue
			}
			if info, err := fs.Stat(from, name); err != nil || !info.Mode().IsRegular() {
				continue
			}
			file, err := from.Open(name)
			if err != nil {
				return nil, err
			}
			err = files.add(name, file, &total)
			if err := errors.Join(err, file.Close()); err != nil {
				return nil, err
			}
		}
	}

	return files, nil
}

// Unpack reads an uploaded zip. Nothing is written to the disk, so a name in it cannot
// lead anywhere.
func Unpack(archive []byte) (Files, error) {
	reader, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		return nil, unreadable()
	}

	entries := map[string]*zip.File{}
	for _, entry := range reader.File {
		name := strings.ReplaceAll(entry.Name, `\`, "/")
		// Systems and editors leave files of their own.
		if !entry.Mode().IsRegular() || !fs.ValidPath(name) || strings.HasPrefix(name, "__MACOSX/") || strings.HasPrefix(path.Base(name), ".") {
			continue
		}
		if entries[name] != nil {
			return nil, refuse(fmt.Sprintf("'%s' is in the archive twice.", name), "reason", "duplicate_file", "file", name)
		}
		entries[name] = entry
	}

	files := Files{}
	total := 0
	root := commonFolder(entries)
	for _, full := range slices.Sorted(maps.Keys(entries)) {
		name := strings.TrimPrefix(full, root)
		if !isModelFile(name) {
			continue
		}
		file, err := entries[full].Open()
		if err != nil {
			return nil, unreadable()
		}
		err = files.add(name, file, &total)
		file.Close()
		var refused *failure.Error
		if err != nil && !errors.As(err, &refused) {
			return nil, unreadable() // the zip is broken inside
		}
		if err != nil {
			return nil, err
		}
	}

	return files, nil
}

// commonFolder is the folder that holds everything, as in a zip of a repository.
func commonFolder(entries map[string]*zip.File) string {
	root := ""
	for name := range entries {
		first, _, nested := strings.Cut(name, "/")
		if !nested || first == folder || root != "" && root != first+"/" {
			return ""
		}
		root = first + "/"
	}

	return root
}

// add counts the bytes it reads: a zip can lie about the size of a file.
func (f Files) add(name string, from io.Reader, total *int) error {
	contents, err := io.ReadAll(io.LimitReader(from, maxFile+1))
	if err != nil {
		return err
	}
	if len(contents) > maxFile {
		return tooLarge(name)
	}
	if *total += len(contents); *total > maxTotal {
		return refuse(fmt.Sprintf("There are more than %d MB of model files.", maxTotal>>20), "reason", "archive_too_large")
	}
	if len(f) == maxFiles {
		return refuse(fmt.Sprintf("There are more than %d model files.", maxFiles), "reason", "too_many_files")
	}
	f[name] = string(contents)

	return nil
}

// Pack gives the same bytes for the same files.
func (f Files) Pack() ([]byte, error) {
	var out bytes.Buffer
	writer := zip.NewWriter(&out)
	for _, name := range slices.Sorted(maps.Keys(f)) {
		entry, err := writer.CreateHeader(&zip.FileHeader{
			Name: name, Method: zip.Deflate, Modified: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		})
		if err != nil {
			return nil, fmt.Errorf("modelcode: %w", err)
		}
		if _, err := io.WriteString(entry, f[name]); err != nil {
			return nil, fmt.Errorf("modelcode: %w", err)
		}
	}
	if err := writer.Close(); err != nil {
		return nil, fmt.Errorf("modelcode: %w", err)
	}

	return out.Bytes(), nil
}

const indexHeader = `# mad-dash semantic models — index (generated, informational).
#
# An import reads the model files themselves; this index is there so that a person
# can see the whole set at a glance.`

// Write gives the files of some models. The comments at the top of each file in existing
// are kept: a team says there who owns it.
func Write(models []*File, existing Files) (Files, error) {
	models = slices.SortedFunc(slices.Values(models), func(a, b *File) int { return strings.Compare(a.Model, b.Model) })
	header := func(name, usual string) string {
		if own := topComments(existing[name]); own != "" {
			return own
		}

		return usual
	}

	files := Files{}
	for _, model := range models {
		name := folder + "/" + model.Model + ".yaml"
		text, err := model.Write(header(name, fileHeader))
		if err != nil {
			return nil, err
		}
		files[name] = text
	}
	index, err := writeIndex(header(indexFile, indexHeader), models)
	files[indexFile] = index

	return files, err
}

func topComments(contents string) string {
	var lines []string
	for line := range strings.Lines(contents) {
		if !strings.HasPrefix(strings.TrimLeft(line, " \t"), "#") {
			break
		}
		lines = append(lines, strings.TrimRight(line, "\r\n"))
	}

	return strings.Join(lines, "\n")
}

func isModelFile(name string) bool {
	extension := path.Ext(name)
	in := path.Dir(name)

	return (extension == ".yaml" || extension == ".yml") && (in == "." || in == folder)
}

func unreadable() error {
	return refuse("The uploaded file is not a readable .zip archive.", "reason", "unreadable_archive")
}
