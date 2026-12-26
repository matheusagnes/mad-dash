package modelcode

import "app/engine/ordered"

// ReadDocument reads a file of the content that is not a model. The version is checked, and
// so is that it only has known keys.
func ReadDocument(path, contents string, known ...string) (*ordered.Map, error) {
	document, err := parse(path, contents)
	if err != nil {
		return nil, err
	}
	if err := checkVersion(document); err != nil {
		return nil, err
	}

	return rename(document, names(append([]string{"version"}, known...)...), path)
}

// WriteDocument gives the text of a file, one value on each line. The comments at its top in
// existing are kept.
func WriteDocument(path, usual string, existing Files, document *ordered.Map) (string, error) {
	header := topComments(existing[path])
	if header == "" {
		header = usual
	}
	whole := &ordered.Map{}
	whole.Set("version", int64(version))
	for name, value := range document.All() {
		whole.Set(name, value)
	}

	return dump(header, scalar(whole))
}

// ProblemOf is how a plan tells a refusal. Any other error comes back.
func ProblemOf(err error) (*Notice, error) { return problemOf(err) }

// IsSlug tells whether a text may name a file and what is in it.
func IsSlug(text string) bool { return checkSlug("", text) == nil }
