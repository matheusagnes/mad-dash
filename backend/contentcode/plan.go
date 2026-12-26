package contentcode

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"maps"
	"path"
	"slices"

	"app/api"
	"app/boards"
	"app/engine/modelcode"
	"app/engine/ordered"
	"app/engine/sqlgen"
	"app/models"
	"app/permissions"
	"app/solutions"
	"app/tenant"
)

// Entry is what happens to one thing. It names the parts that change and never what they say,
// which may be SQL.
type Entry struct {
	Kind    Kind              `json:"kind"`
	Key     string            `json:"key"`
	Name    string            `json:"name"`
	Status  modelcode.Status  `json:"status"`
	File    string            `json:"file,omitzero"`
	Changes []string          `json:"changes"`
	Error   *modelcode.Notice `json:"error,omitzero"`
}

// Plan is what applying some files would do, all of it or nothing.
type Plan struct {
	Entries   []*Entry           `json:"entries"`
	Notices   []modelcode.Notice `json:"warnings"`
	Counts    map[string]int     `json:"counts"`
	CanApply  bool               `json:"canApply"`
	Applied   bool               `json:"applied"`
	Published int                `json:"published"`
	// Review is another one when the files or what they would change are not the same.
	Review string `json:"review"`
}

func (p *Plan) note(code, message, file string) {
	details := &ordered.Map{}
	details.Set("file", file)
	p.Notices = append(p.Notices, modelcode.Notice{Code: code, Message: message, Details: details})
}

// item is a thing that a file has.
type item struct {
	kind      Kind
	key, path string
	document  *ordered.Map
	err       error
}

// The name of each thing in its file, and the others that it may have.
var written = map[Kind][]string{
	Collections: {"collection", "name", "description", "color", "parent", "official", "restricted"},
	Themes:      {"name", "look"},
	Maps:        {"name", "drawing"},
	Snippets:    {"name", "description", "sql"},
	Glossary:    {"term", "definition"},
	Timelines:   {"timeline", "name", "description", "icon", "color", "archived", "dashboard", "model", "events"},
	Cards:       {"card", "name", "description", "collection", "dashboard", "kind", "model", "source", "spec"},
	Dashboards:  {"dashboard", "name", "description", "collection", "theme", "published", "refresh", "timelines", "filters", "layout"},
}

// work is some files on their way into the organization of the context.
type work struct {
	*Content
	may       *permissions.Permissions
	files     modelcode.Files
	plan      *Plan
	modelPlan *modelcode.Plan
	items     map[Kind][]item
	// By slug, as the files would leave them.
	datasets  map[string]*models.Dataset
	cardsRead map[string]*card
	sources   map[int64]*models.DataSource
	folders   map[string]int64
	looks     map[string]int64
	unsaved   boards.Unsaved // nil once they are being saved
	prune     bool
	gone      map[string]bool // dashboards that went to the trash
}

// NewPlan tells what applying the files would do. It writes nothing.
func NewPlan(ctx context.Context, may *permissions.Permissions, files modelcode.Files, prune bool) (*Plan, error) {
	w, err := prepare(ctx, may, files, prune)
	if err != nil {
		return nil, err
	}

	return w.plan, nil
}

// Same names the files that already say what there is here, whatever way they are written in.
func Same(ctx context.Context, may *permissions.Permissions, files modelcode.Files) (map[string]bool, error) {
	plan, err := NewPlan(ctx, may, files, true)
	if err != nil {
		return nil, err
	}
	same, unwritten := map[string]bool{}, false
	for _, entry := range plan.Entries {
		is, seen := same[entry.File]
		same[entry.File] = entry.Status == modelcode.Unchanged && (is || !seen)
		// All the terms are in one file.
		unwritten = unwritten || entry.Kind == Glossary && entry.File == ""
	}
	delete(same, "")
	if unwritten {
		delete(same, termsFile)
	}

	return same, nil
}

func prepare(ctx context.Context, may *permissions.Permissions, files modelcode.Files, prune bool) (*work, error) {
	content, err := Read(ctx, may)
	if err != nil {
		return nil, err
	}
	w := &work{
		Content: content, may: may, files: files, prune: prune, items: map[Kind][]item{},
		plan:     &Plan{Entries: []*Entry{}, Notices: []modelcode.Notice{}, Counts: map[string]int{}, CanApply: true},
		datasets: map[string]*models.Dataset{}, cardsRead: map[string]*card{}, sources: map[int64]*models.DataSource{},
	}
	w.read()
	w.name()
	w.sortCards()
	w.unsaved = w.next
	err = each(ctx, tenant.Query[models.DataSource](ctx), func(source *models.DataSource) { w.sources[source.ID] = source })
	if err != nil {
		return nil, err
	}

	if err := compare(w, w.collections, w.readCollection); err != nil {
		return nil, err
	}
	if err := compare(w, w.themes, func(it item, now *models.Theme) (*models.Theme, error) { return readTheme(ctx, it, now) }); err != nil {
		return nil, err
	}
	if err := compare(w, w.maps, func(it item, now *models.RegionMap) (*models.RegionMap, error) { return w.readMap(ctx, it, now) }); err != nil {
		return nil, err
	}
	if err := w.compareModels(ctx); err != nil {
		return nil, err
	}
	if err := compare(w, w.snippets, func(it item, now *models.SQLSnippet) (*models.SQLSnippet, error) { return readSnippet(ctx, it, now) }); err != nil {
		return nil, err
	}
	if err := compare(w, w.terms, func(it item, now *models.GlossaryTerm) (*models.GlossaryTerm, error) { return readTerm(ctx, it, now) }); err != nil {
		return nil, err
	}
	if err := compare(w, w.timelines, func(it item, now *events) (*events, error) { return w.readTimeline(ctx, it, now) }); err != nil {
		return nil, err
	}
	err = compare(w, w.cards, func(it item, now *card) (*card, error) {
		next, err := w.readCard(ctx, it, now)
		if next != nil {
			w.cardsRead[it.key] = next
		}

		return next, err
	})
	if err != nil {
		return nil, err
	}
	if err := compare(w, w.boards, func(it item, now *board) (*board, error) { return w.readBoard(ctx, it, now) }); err != nil {
		return nil, err
	}

	for _, status := range []modelcode.Status{modelcode.Created, modelcode.Updated, modelcode.Unchanged, modelcode.Removed, modelcode.Unmanaged, modelcode.Conflict} {
		w.plan.Counts[string(status)] = 0
	}
	for _, entry := range w.plan.Entries {
		w.plan.Counts[string(entry.Status)]++
		w.plan.CanApply = w.plan.CanApply && entry.Status != modelcode.Conflict
	}
	if len(files) == 0 {
		w.plan.CanApply = false
		w.plan.note("no_files", "No content files were found.", "")
	}
	entries, err := json.Marshal([]any{w.plan.Entries, w.files}, json.Deterministic(true))
	sum := sha256.Sum256(entries)
	w.plan.Review = hex.EncodeToString(sum[:])

	return w, err
}

// read takes the files apart. The models have a reader of their own.
func (w *work) read() {
	seen := map[Kind]map[string]string{}
	add := func(it item) {
		if seen[it.kind] == nil {
			seen[it.kind] = map[string]string{}
		}
		if first := seen[it.kind][it.key]; first != "" && it.err == nil {
			it.err = refuse(fmt.Sprintf("%q is in two files, %s and %s.", it.key, first, it.path), "reason", "duplicate_key", "files", []any{first, it.path})
		}
		seen[it.kind][it.key] = it.path
		w.items[it.kind] = append(w.items[it.kind], it)
	}
	for _, name := range slices.Sorted(maps.Keys(w.files)) {
		kind := Kind(path.Dir(name))
		switch kind {
		case ".", Models:
			continue
		case Glossary:
			document, err := modelcode.ReadDocument(name, w.files[name], "terms")
			if err != nil {
				add(item{kind: kind, key: name, path: name, err: err})

				continue
			}
			terms, _ := document.Get("terms")
			list, isList := terms.([]any)
			if terms != nil && !isList {
				add(item{kind: kind, key: name, path: name, err: refuse(`"terms" must be a list.`, "field", "terms")})
			}
			for i, term := range list {
				it := item{kind: kind, key: fmt.Sprintf("%s[%d]", name, i), path: name}
				if one, ok := term.(*ordered.Map); ok {
					it.document = one
					it.identify()
				} else {
					it.err = refuse("Each term must have a name and a definition.", "field", "terms")
				}
				add(it)
			}
		default:
			it := item{kind: kind, key: name, path: name}
			if it.document, it.err = modelcode.ReadDocument(name, w.files[name], written[kind]...); it.err == nil {
				it.identify()
			}
			add(it)
		}
	}
}

// identify finds what the thing is called. A slug is what others lead to it by.
func (it *item) identify() {
	identity := written[it.kind][0]
	value, _ := it.document.Get(identity)
	key, _ := value.(string)
	switch it.kind {
	case Themes, Maps, Snippets, Glossary:
		if key == "" {
			it.err = refuse(fmt.Sprintf("%q is required.", identity), "field", identity)

			return
		}
	default:
		if !modelcode.IsSlug(key) {
			it.err = refuse(fmt.Sprintf("%q must be a slug (lowercase letters, digits and single dashes).", identity), "field", identity, "value", key)

			return
		}
	}
	it.key = key
}

// name gives a ULID that nothing has to what does not exist yet, for the others to lead to it.
func (w *work) name() {
	n := 0
	place := func(slugs, ulids map[string]string, slug string) {
		if ulids[slug] == "" {
			n++
			ulid := fmt.Sprintf("%026d", n)
			ulids[slug], slugs[ulid] = ulid, slug
		}
	}
	for _, it := range w.items[Maps] {
		place(w.slugs.Maps, w.ulids.Maps, ofMap+it.key)
	}
	for _, it := range w.items[Cards] {
		place(w.slugs.Widgets, w.ulids.Widgets, it.key)
	}
	for _, it := range w.items[Dashboards] {
		place(w.slugs.Boards, w.ulids.Boards, it.key)
	}
	for _, it := range w.items[Timelines] {
		place(w.timelineSlugs, w.timelineULIDs, it.key)
	}
}

// placeModel is name for a model, which is only known after its plan.
func (w *work) placeModel(slug string, n int) {
	if w.ulids.Models[slug] == "" {
		ulid := fmt.Sprintf("m%025d", n)
		w.ulids.Models[slug], w.slugs.Models[ulid] = ulid, slug
	}
}

// sortCards puts each card after the ones that it reads. The ones that read each other in a
// circle are refused later, as in the studio.
func (w *work) sortCards() {
	at := map[string]int{}
	for i, it := range w.items[Cards] {
		at[it.key] = i
	}
	sorted, seen := []item{}, map[int]bool{}
	var add func(i int)
	add = func(i int) {
		if seen[i] {
			return
		}
		seen[i] = true
		it := w.items[Cards][i]
		if it.document != nil {
			spec, _ := it.document.Get("spec")
			answers, _ := solutions.CardsRead(spec)
			for _, slug := range answers {
				if other, ok := at[slug]; ok {
					add(other)
				}
			}
		}
		sorted = append(sorted, it)
	}
	for i := range w.items[Cards] {
		add(i)
	}
	w.items[Cards] = sorted
}

// next gives a card or a model as the files would leave it, to the cards that read it.
func (w *work) next(named sqlgen.Source) (*models.Widget, *models.Dataset) {
	if named.Model != "" {
		return nil, w.datasets[w.slugs.Models[named.Model]]
	}
	if next := w.cardsRead[w.slugs.Widgets[named.Widget]]; next != nil {
		return &next.Widget, w.datasets[next.model]
	}

	return nil, nil
}

func (w *work) has(kind Kind, key string) bool {
	return slices.ContainsFunc(w.items[kind], func(it item) bool { return it.key == key })
}

func compare[M any](w *work, s *shelf[M], read func(it item, now *M) (*M, error)) error {
	for _, it := range w.items[s.kind] {
		entry := &Entry{Kind: s.kind, Key: it.key, Name: it.key, File: it.path, Changes: []string{}}
		w.plan.Entries = append(w.plan.Entries, entry)
		if err := compareOne(w, s, it, entry, read); err != nil {
			problem, err := problemOf(err)
			if err != nil {
				return err
			}
			entry.Status, entry.Error = modelcode.Conflict, problem
		}
	}
	for _, key := range sorted(s.stored) {
		if !w.has(s.kind, key) {
			w.plan.Entries = append(w.plan.Entries, &Entry{Kind: s.kind, Key: key, Name: key, Status: w.rest(s.kind), Changes: []string{}})
		}
	}

	return nil
}

// rest is what happens to what no file has. A collection that goes away opens what it had
// inside, and a theme does not come back, so somebody does it by hand.
func (w *work) rest(kind Kind) modelcode.Status {
	if w.prune && kind != Collections && kind != Themes {
		return modelcode.Removed
	}

	return modelcode.Unmanaged
}

func compareOne[M any](w *work, s *shelf[M], it item, entry *Entry, read func(it item, now *M) (*M, error)) error {
	if it.err != nil {
		return it.err
	}
	if name, _ := it.document.Get("name"); name != nil {
		entry.Name, _ = name.(string)
	}
	now := s.stored[it.key]
	if now == nil && s.trashed[it.key] {
		return refuse(fmt.Sprintf("%q is in the trash. Restore it, or erase it, before applying this file.", it.key), "reason", "slug_in_trash")
	}
	next, err := read(it, now)
	if err != nil {
		return err
	}
	after, err := s.write(next)
	if err != nil {
		return err
	}
	if now == nil {
		entry.Status, s.next[it.key] = modelcode.Created, next

		return nil
	}
	before, err := s.write(now)
	if err != nil {
		// What is there leads to something that was erased. The file mends it.
		before = &ordered.Map{}
	}
	if entry.Changes, err = differences(before, after); err != nil {
		return err
	}
	entry.Status = modelcode.Unchanged
	if len(entry.Changes) > 0 {
		entry.Status, s.next[it.key] = modelcode.Updated, next
	}

	return nil
}

// differences names what is not the same in two files. Whether a dashboard is published is
// something that is done, and not a part of it.
func differences(before, after *ordered.Map) ([]string, error) {
	changed := []string{}
	names := []string{}
	for _, document := range []*ordered.Map{before, after} {
		for name := range document.All() {
			if name != "published" && !slices.Contains(names, name) {
				names = append(names, name)
			}
		}
	}
	for _, name := range names {
		a, _ := before.Get(name)
		b, _ := after.Get(name)
		x, err := ordered.Hash(a)
		if err != nil {
			return nil, err
		}
		y, err := ordered.Hash(b)
		if err != nil {
			return nil, err
		}
		if x != y {
			changed = append(changed, name)
		}
	}

	return changed, nil
}

func (w *work) compareModels(ctx context.Context) error {
	files := modelcode.Files{}
	for name, text := range w.files {
		if in := path.Dir(name); in == "." || Kind(in) == Models {
			files[name] = text
		}
	}
	plan, err := w.models.Plan(files, false)
	if err != nil {
		return err
	}
	w.modelPlan = plan
	for _, notice := range plan.Notices {
		if notice.Code != "no_models" {
			w.plan.Notices = append(w.plan.Notices, notice)
		}
	}
	for i := range plan.Entries {
		model := &plan.Entries[i]
		entry := &Entry{Kind: Models, Key: model.Model, Name: model.Name, Status: model.Status, File: model.Path, Changes: []string{}, Error: model.Error}
		for _, change := range model.Changes {
			entry.Changes = append(entry.Changes, change.Section)
		}
		w.plan.Entries = append(w.plan.Entries, entry)
		switch model.Status {
		case modelcode.Created, modelcode.Updated:
			if w.datasets[model.Model], err = w.models.Next(model.File); err != nil {
				return err
			}
			w.placeModel(model.Model, i)
			if stored := w.models.Stored(model.Model); stored != nil {
				if err := w.mayOpen(ctx, w.folderOf(stored.CollectionID), model.File.Collection, model.Path); err != nil {
					return err
				}
			}
		case modelcode.Unchanged:
			w.datasets[model.Model] = w.models.Stored(model.Model)
		case modelcode.Unmanaged:
			w.datasets[model.Model] = w.models.Stored(model.Model)
			entry.Status = w.rest(Models)
		}
	}

	return nil
}

// problemOf keeps the code and the details of a refusal, which the studio translates.
func problemOf(err error) (*modelcode.Notice, error) {
	if refused, ok := errors.AsType[*api.Error](err); ok {
		details := &ordered.Map{}
		if fields, ok := refused.Details.(*ordered.Map); ok {
			details = fields
		}

		return &modelcode.Notice{Code: refused.Code, Message: refused.Message, Details: details}, nil
	}

	return modelcode.ProblemOf(err)
}
