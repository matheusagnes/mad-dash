package modelcode

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"app/engine/failure"
	"app/engine/ordered"
)

// Status is what applying a set of files does to a model.
type Status string

const (
	Created   Status = "created"
	Updated   Status = "updated"
	Unchanged Status = "unchanged"
	Conflict  Status = "conflict"  // the file cannot be applied
	Removed   Status = "removed"   // no file has it, and the caller asked to prune
	Unmanaged Status = "unmanaged" // no file has it, and it stays
)

var statuses = []Status{Created, Updated, Unchanged, Conflict, Removed, Unmanaged}

// Organization is what the files are compared with.
type Organization struct {
	Sources []Source
	Models  map[string]*File // by slug, with the slug of the source
	Trashed []string         // slugs of models in the trash, which still hold their name
	Hidden  []string         // slugs of models that whoever asks may not know of
	// Unreadable are slugs of models whose definition is broken. There is nothing to
	// compare a file with, and nothing says that they are the same model.
	Unreadable []string
	// TrashedFolders are slugs of collections in the trash. One that does not exist is
	// created, and one in the trash cannot be: it still holds its name.
	TrashedFolders []string
}

// Source is a connection. Its credentials are never in a file, so an import never makes one.
type Source struct {
	Slug, Name, Engine string
	Trashed            bool
}

// Plan is what an import would do. Applying it is saving what it says, all or nothing.
type Plan struct {
	Prune   bool
	Applied bool
	Entries []Entry
	Notices []Notice
}

type Entry struct {
	Status  Status   `json:"status"`
	Model   string   `json:"model"`
	Name    string   `json:"name"`
	Path    string   `json:"file,omitzero"`
	Changes []Change `json:"changes,omitempty"`
	Error   *Notice  `json:"error,omitzero"`
	// File is what to save when it is created or updated.
	File *File `json:"-"`
}

// NewPlan reads the files and compares them with what there is. A file that cannot be
// applied is a conflict in the plan, not an error.
func NewPlan(files Files, organization Organization, prune bool) (*Plan, error) {
	items, notices := read(files)
	plan := &Plan{Prune: prune, Notices: notices}
	mentioned := map[string]bool{}
	for _, it := range items {
		mentioned[it.model] = true
		entry, err := it.entry(organization)
		if err != nil {
			problem, err := problemOf(err)
			if err != nil {
				return nil, err
			}
			entry = Entry{Status: Conflict, Model: it.model, Name: it.model, Error: problem}
		}
		entry.Path = it.path
		plan.Entries = append(plan.Entries, entry)
	}

	rest := Unmanaged
	if prune {
		rest = Removed
	}
	for _, slug := range slices.Sorted(maps.Keys(organization.Models)) {
		if !mentioned[slug] {
			plan.Entries = append(plan.Entries, Entry{Status: rest, Model: slug, Name: organization.Models[slug].Name})
		}
	}

	return plan, nil
}

func (it item) entry(organization Organization) (Entry, error) {
	if it.err != nil {
		return Entry{}, it.err
	}
	source, err := organization.source(it.file)
	if err != nil {
		return Entry{}, err
	}
	it.file.Source = source.Slug
	if err := it.file.Check(source.Engine); err != nil {
		return Entry{}, err
	}

	entry := Entry{Status: Created, Model: it.model, Name: it.file.Name, File: it.file}
	stored := organization.Models[it.model]
	if folder := it.file.Collection; slices.Contains(organization.TrashedFolders, folder) && (stored == nil || stored.Collection != folder) {
		return Entry{}, refuse(fmt.Sprintf("Collection '%s' is in the trash. Restore it before importing models into it.", folder),
			"model", it.model, "field", "collection", "reason", "collection_in_trash")
	}
	switch {
	case stored == nil && slices.Contains(organization.Hidden, it.model):
		return Entry{}, refuse(fmt.Sprintf("The address '%s' is taken.", it.model), "model", it.model, "reason", "slug_taken")
	case stored == nil && slices.Contains(organization.Unreadable, it.model):
		return Entry{}, refuse(fmt.Sprintf("What is stored of model '%s' cannot be read. Delete it before importing a model under the same slug.", it.model),
			"model", it.model, "reason", "unreadable_model")
	case stored == nil && slices.Contains(organization.Trashed, it.model):
		return Entry{}, refuse(fmt.Sprintf("Model '%s' is in the trash. Restore it (or empty the trash) before importing a model under the same slug.", it.model),
			"model", it.model, "reason", "slug_in_trash")
	case stored == nil:
		return entry, nil
	case stored.Source != source.Slug:
		return Entry{}, refuse(fmt.Sprintf("Model '%s' already reads from a different connection. Moving a model between connections is not supported — every widget, cache key and materialized table hangs off it.", it.model),
			"model", it.model, "field", "source", "reason", "source_change_unsupported")
	}
	entry.Status = Updated
	if entry.Changes = Compare(stored, it.file); entry.Changes == nil {
		entry.Status, entry.File = Unchanged, nil
	}

	return entry, nil
}

// source finds a connection by its slug or, as a person would write it, by its name.
func (o Organization) source(file *File) (Source, error) {
	i := slices.IndexFunc(o.Sources, func(s Source) bool { return s.Slug == file.Source })
	if i < 0 {
		i = slices.IndexFunc(o.Sources, func(s Source) bool { return strings.EqualFold(s.Name, file.Source) })
	}
	if i < 0 {
		var available []string
		for _, source := range o.Sources {
			available = append(available, source.Slug)
		}
		slices.Sort(available)

		return Source{}, refuse(fmt.Sprintf("Connection '%s' does not exist in this organization. Connections are never created by an import — they carry credentials.", file.Source),
			"model", file.Model, "field", "source", "reason", "unknown_source", "available", anys(available))
	}
	if o.Sources[i].Trashed {
		return Source{}, refuse(fmt.Sprintf("Connection '%s' is in the trash. Restore it before importing models that read from it.", file.Source),
			"model", file.Model, "field", "source", "reason", "source_in_trash")
	}

	return o.Sources[i], nil
}

// Refusal is why a plan cannot be applied, or nil.
func (p *Plan) Refusal() error {
	var conflicts []any
	for _, entry := range p.Entries {
		if entry.Status == Conflict {
			details := &ordered.Map{}
			details.Set("model", entry.Model)
			details.Set("error", *entry.Error)
			conflicts = append(conflicts, details)
		}
	}
	if conflicts == nil {
		return nil
	}

	return refuse(fmt.Sprintf("Refusing to apply: %d model file(s) cannot be applied.", len(conflicts)), "conflicts", conflicts)
}

// Counts tells how many models each status has.
func (p *Plan) Counts() map[Status]int {
	counts := map[Status]int{}
	for _, entry := range p.Entries {
		counts[entry.Status]++
	}

	return counts
}

func (p *Plan) MarshalJSON() ([]byte, error) {
	counts := p.Counts()
	all := &ordered.Map{}
	for _, status := range statuses {
		all.Set(string(status), counts[status])
	}

	return json.Marshal(struct {
		Prune     bool         `json:"prune"`
		Counts    *ordered.Map `json:"counts"`
		Conflicts int          `json:"conflicts"`
		Entries   []Entry      `json:"entries"`
		Notices   []Notice     `json:"warnings"`
		Applied   bool         `json:"applied,omitzero"`
	}{p.Prune, all, counts[Conflict], p.Entries, p.Notices, p.Applied})
}

// problemOf keeps the code and the details of a refusal: the frontend translates them.
// Any other error is a fault of ours, and comes back.
func problemOf(err error) (*Notice, error) {
	var refused *failure.Error
	if !errors.As(err, &refused) {
		return nil, err
	}
	details := refused.Details
	if details == nil {
		details = &ordered.Map{}
	}

	return &Notice{refused.Code, refused.Message, details}, nil
}
