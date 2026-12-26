package solutions

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/boards"
	"app/content"
	"app/engine/dashboard"
	"app/engine/failure"
	"app/engine/ordered"
	"app/engine/places"
	"app/models"
	"app/permissions"
	"app/rowaccess"
	"app/semantic"
	"app/tenant"
)

type Status string

const (
	Created   Status = "created"
	Updated   Status = "updated"
	Unchanged Status = "unchanged"
	Conflict  Status = "conflict"
	Unmanaged Status = "unmanaged" // it is not in the package any more, and stays
)

// Entry is what happens to one thing of the package. It names the parts that change and
// never what they say, which may be SQL.
type Entry struct {
	Kind      Kind     `json:"kind"`
	Key       string   `json:"key"`
	Name      string   `json:"name"`
	Status    Status   `json:"status"`
	Reason    *string  `json:"reason"`
	ErrorCode *string  `json:"errorCode"`
	Changes   []string `json:"changes"`
}

type Plan struct {
	Key         string   `json:"key"`
	Name        string   `json:"name"`
	Entries     []*Entry `json:"entries"`
	CanApply    bool     `json:"canApply"`
	ReviewToken string   `json:"reviewToken"`
}

type Result struct {
	*Plan
	Applied    bool     `json:"applied"`
	Dashboards []Opened `json:"dashboards"`
}

type Opened struct {
	ULID string `json:"ulid"`
	Name string `json:"name"`
}

// Install is a package on its way into the organization of the context.
type Install struct {
	Document *Document
	// Mapping gives the ULID of a connection for each source of the package.
	Mapping map[string]any
	// Key names the installation. The same package may be installed twice, with two keys.
	Key string
	// Collection is where what it makes is filed, or nil for none. What it only changes stays where it is.
	Collection *int64
}

// Made are the dashboards that installations have and the member may see, by the key of each one.
func Made(ctx context.Context, may *permissions.Permissions, keys ...string) (map[string][]Opened, error) {
	of, err := owners(ctx, keys)
	if err != nil || len(of) == 0 {
		return nil, err
	}
	boards, err := content.Query[models.Dashboard](ctx, may).WhereIn("ulid", sorted(of)).OrderBy("id").Get(ctx)
	made := map[string][]Opened{}
	for _, board := range boards {
		made[of[board.ULID]] = append(made[of[board.ULID]], Opened{board.ULID, board.Name})
	}

	return made, err
}

// Stands tells whether an installation still has a dashboard, even one that the member may not know of.
func Stands(ctx context.Context, key string) (bool, error) {
	of, err := owners(ctx, []string{key})
	if err != nil || len(of) == 0 {
		return false, err
	}

	return tenant.Query[models.Dashboard](ctx).WhereIn("ulid", sorted(of)).Exists(ctx)
}

// owners are the keys of installations by the ULID of each dashboard that they made.
func owners(ctx context.Context, keys []string) (map[string]string, error) {
	installations, err := tenant.Query[models.SolutionInstallation](ctx).WhereIn("key", keys).Get(ctx)
	if err != nil || len(installations) == 0 {
		return nil, err
	}
	of := map[string]string{}
	for _, one := range installations {
		var made resources
		if err := json.Unmarshal([]byte(one.Resources), &made); err != nil {
			return nil, err
		}
		for _, board := range made.Dashboards {
			of[board.ULID] = one.Key
		}
	}

	return of, nil
}

// Forget leaves what an installation made to whoever has it: the same key makes others.
func Forget(ctx context.Context, key string) error {
	_, err := tenant.Query[models.SolutionInstallation](ctx).WhereEq("key", key).Delete(ctx)

	return err
}

// resource is what an installation remembers of something that it made.
type resource struct {
	ULID  string `json:"ulid"`
	State string `json:"state"` // a hash of what was written
}

type resources struct {
	Models     map[string]resource `json:"models"`
	Widgets    map[string]resource `json:"widgets"`
	Dashboards map[string]resource `json:"dashboards"`
	Maps       map[string]string   `json:"maps,omitzero"` // the ULID of each one, whatever its name is now
}

// target is something of the package in the organization. Now is nil until it is created.
type target[M any] struct {
	entry *Entry
	now   *M
	next  M
}

type work struct {
	Install
	may       *permissions.Permissions
	plan      *Plan
	stored    *models.SolutionInstallation // nil for the first time
	installed resources
	sources   map[string]*models.DataSource
	models    map[string]*target[models.Dataset]
	widgets   map[string]*target[models.Widget]
	boards    map[string]*target[models.Dashboard]
	maps      map[string]*models.RegionMap // the ones to make
	ulids     References
}

// Plan tells what installing would do. It writes nothing.
func (i Install) Plan(ctx context.Context, may *permissions.Permissions, secret []byte) (*Plan, error) {
	w, err := i.prepare(ctx, may, secret, false)
	if err != nil {
		return nil, err
	}

	return w.plan, nil
}

// Apply does what somebody reviewed, all of it or nothing.
func (i Install) Apply(ctx context.Context, may *permissions.Permissions, secret []byte, reviewed string) (*Result, error) {
	return i.put(ctx, may, secret, func(plan *Plan) error {
		if !hmac.Equal([]byte(plan.ReviewToken), []byte(reviewed)) {
			return refuse("review_stale", "")
		}

		return nil
	})
}

// Put is Apply for what nobody has to review: it makes what is missing and changes what is still
// as it was made. A plan with a conflict writes nothing.
func (i Install) Put(ctx context.Context, may *permissions.Permissions) (*Result, error) {
	return i.put(ctx, may, nil, func(*Plan) error { return nil })
}

func (i Install) put(ctx context.Context, may *permissions.Permissions, secret []byte, check func(*Plan) error) (*Result, error) {
	var result *Result
	err := db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		w, err := i.prepare(ctx, may, secret, true)
		if err != nil {
			return err
		}
		if err := check(w.plan); err != nil {
			return err
		}
		if !w.plan.CanApply {
			return refuse("package_conflicts", "")
		}
		if err := w.write(ctx); err != nil {
			return err
		}
		result = &Result{Plan: w.plan, Applied: true, Dashboards: []Opened{}}
		for _, board := range w.Document.Dashboards {
			result.Dashboards = append(result.Dashboards, Opened{w.ulids.Boards[board.Key], board.Name})
		}

		return w.remember(ctx)
	})

	return result, err
}

func (i Install) prepare(ctx context.Context, may *permissions.Permissions, secret []byte, lock bool) (*work, error) {
	w := &work{
		Install: i, may: may, plan: &Plan{Key: i.Key, Name: i.Document.Name, Entries: []*Entry{}, CanApply: true},
		models: map[string]*target[models.Dataset]{}, widgets: map[string]*target[models.Widget]{}, boards: map[string]*target[models.Dashboard]{},
		ulids: References{Models: map[string]string{}, Widgets: map[string]string{}, Boards: map[string]string{}, Maps: map[string]string{}},
		maps:  map[string]*models.RegionMap{},
	}
	if err := w.connect(ctx, lock); err != nil {
		return nil, err
	}
	stored, err := locked(tenant.Query[models.SolutionInstallation](ctx).WhereEq("key", i.Key), lock).First(ctx)
	if err == nil {
		w.stored = &stored
		err = json.Unmarshal([]byte(stored.Resources), &w.installed)
	} else if db.IsNotFound(err) {
		err = nil
	}
	if err != nil {
		return nil, err
	}

	datasets, err := installed[models.Dataset](ctx, may, w.installed.Models, lock)
	if err != nil {
		return nil, err
	}
	widgets, err := installed[models.Widget](ctx, may, w.installed.Widgets, lock)
	if err != nil {
		return nil, err
	}
	dashboards, err := installed[models.Dashboard](ctx, may, w.installed.Dashboards, lock)
	if err != nil {
		return nil, err
	}
	// The plan says how each one differs from the package.
	if err := knowAll(ctx, datasets, widgets); err != nil {
		return nil, err
	}
	// Every ULID has to be known before the first thing is checked: dashboards lead to each
	// other. What does not exist yet gets one that nothing has.
	for n, entry := range i.Document.Models {
		w.models[entry.Key], w.ulids.Models[entry.Key] = place(datasets[entry.Key], func(d *models.Dataset) string { return d.ULID }, n)
	}
	for n, entry := range i.Document.Widgets {
		w.widgets[entry.Key], w.ulids.Widgets[entry.Key] = place(widgets[entry.Key], func(d *models.Widget) string { return d.ULID }, n)
	}
	for n, entry := range i.Document.Dashboards {
		w.boards[entry.Key], w.ulids.Boards[entry.Key] = place(dashboards[entry.Key], func(d *models.Dashboard) string { return d.ULID }, n)
	}

	if err := w.findMaps(ctx); err != nil {
		return nil, err
	}
	for _, entry := range i.Document.Models {
		to := w.models[entry.Key]
		to.entry = &Entry{Kind: modelKind, Key: entry.Key, Name: entry.Name}
		at := permissions.Place{}
		if to.now != nil {
			at = permissions.Place{Collection: to.now.CollectionID, Source: &to.now.DataSourceID}
		}
		if err := review(w, to, w.installed.Models[entry.Key], at, w.defineModel(entry), stateOfModel, changesOfModel); err != nil {
			return nil, err
		}
	}
	w.unmanaged(modelKind, w.installed.Models, func(key string) (string, bool) {
		dataset := datasets[key]
		if dataset == nil || w.models[key] != nil {
			return "", false
		}

		return dataset.Name, true
	})
	for _, entry := range i.Document.Widgets {
		to := w.widgets[entry.Key]
		to.entry = &Entry{Kind: widgetKind, Key: entry.Key, Name: entry.Name}
		at := permissions.Place{}
		if to.now != nil {
			at = permissions.Place{Collection: to.now.CollectionID, Source: &to.now.DataSourceID}
		}
		if err := review(w, to, w.installed.Widgets[entry.Key], at, w.defineWidget(ctx, entry), stateOfWidget, changesOfWidget); err != nil {
			return nil, err
		}
	}
	w.unmanaged(widgetKind, w.installed.Widgets, func(key string) (string, bool) {
		found := widgets[key]
		if found == nil || w.widgets[key] != nil {
			return "", false
		}

		return found.Name, true
	})
	for _, entry := range i.Document.Dashboards {
		to := w.boards[entry.Key]
		to.entry = &Entry{Kind: boardKind, Key: entry.Key, Name: entry.Name}
		at := permissions.Place{}
		if to.now != nil {
			at = permissions.Place{Collection: to.now.CollectionID}
		}
		if err := review(w, to, w.installed.Dashboards[entry.Key], at, w.defineBoard(entry), stateOfBoard, changesOfBoard); err != nil {
			return nil, err
		}
	}
	w.unmanaged(boardKind, w.installed.Dashboards, func(key string) (string, bool) {
		board := dashboards[key]
		if board == nil || w.boards[key] != nil {
			return "", false
		}

		return board.Name, true
	})
	w.plan.ReviewToken, err = w.sign(ctx, secret)

	return w, err
}

// findMaps looks for each map of the package. One that the package brought before, or that has the
// same name, is the one: somebody here may have drawn it better.
func (w *work) findMaps(ctx context.Context) error {
	if len(w.Document.Maps) == 0 {
		return nil
	}
	count, err := tenant.Query[models.RegionMap](ctx).Count(ctx)
	if err != nil {
		return err
	}
	for n, one := range w.Document.Maps {
		entry := &Entry{Kind: mapKind, Key: one.Key, Name: one.Name, Status: Unchanged, Changes: []string{}}
		w.plan.Entries = append(w.plan.Entries, entry)
		refused := func(reason string) {
			entry.Status, entry.Reason, w.plan.CanApply = Conflict, &reason, false
		}
		w.ulids.Maps[one.Key] = fmt.Sprintf("%026d", n+1)
		known := w.installed.Maps[one.Key]
		isThere, err := tenant.Query[models.RegionMap](ctx).WhereEq("ulid", known).Exists(ctx)
		if err != nil {
			return err
		}
		if isThere {
			w.ulids.Maps[one.Key] = known

			continue
		}
		same, err := tenant.WithTrash[models.RegionMap](ctx).WhereEq("name", one.Name).Select("ulid", "deleted_at").Get[models.RegionMap](ctx)
		if err != nil {
			return err
		}
		if len(same) > 0 {
			w.ulids.Maps[one.Key] = same[0].ULID
			if same[0].DeletedAt != nil {
				refused("map_in_trash")
			}

			continue
		}
		drawn, err := places.Drawn(one.Drawing)
		if err != nil {
			refused("invalid_map")

			continue
		}
		if count++; count > models.MaxRegionMaps {
			refused("too_many_maps")

			continue
		}
		entry.Status = Created
		w.maps[one.Key] = &models.RegionMap{Name: one.Name, Drawing: string(drawn.File), Places: drawn.Count(), CreatedBy: tenant.Author(ctx)}
	}

	return nil
}

// knowAll refuses who may not know of everything in what is installed. The rules about rows were asked
// before, so it is about what others have in the lake.
func knowAll(ctx context.Context, datasets map[string]*models.Dataset, widgets map[string]*models.Widget) error {
	lake, err := rowaccess.LakeOfOthers(ctx)
	if err != nil || lake == nil {
		return err
	}
	for _, dataset := range datasets {
		if dataset != nil && dataset.DataSourceID == lake.ID {
			if err := semantic.MustKnowAll(ctx, lake, dataset); err != nil {
				return err
			}
		}
	}
	for _, w := range widgets {
		if w != nil && w.DataSourceID == lake.ID {
			if err := mustKnow(ctx, w); err != nil {
				return err
			}
		}
	}

	return nil
}

// connect finds the connections that were chosen, one for each source of the package.
func (w *work) connect(ctx context.Context, lock bool) error {
	w.sources = map[string]*models.DataSource{}
	for _, source := range w.Document.Sources {
		ulid, _ := w.Mapping[source.Key].(string)
		if ulid == "" {
			return refuse("missing_source", source.Key)
		}
		found, err := locked(content.Query[models.DataSource](ctx, w.may).WhereEq("ulid", ulid), lock).First(ctx)
		if err != nil {
			return err
		}
		if found.Engine != source.Engine {
			return refuse("engine_mismatch", source.Key)
		}
		w.sources[source.Key] = &found
	}
	for key := range w.Mapping {
		if w.sources[key] == nil {
			return refuse("unknown_source", "")
		}
	}

	return nil
}

func locked[M any](query *model.Builder[M], lock bool) *model.Builder[M] {
	if lock {
		return query.LockForUpdate()
	}

	return query
}

// installed finds what is still there of an installation and the member may see, by key.
func installed[M models.Dataset | models.Widget | models.Dashboard](ctx context.Context, may *permissions.Permissions, known map[string]resource, lock bool) (map[string]*M, error) {
	if len(known) == 0 {
		return nil, nil
	}
	keys := map[string]string{}
	var ulids []string
	for _, key := range sorted(known) {
		keys[known[key].ULID] = key
		ulids = append(ulids, known[key].ULID)
	}
	rows, err := locked(content.Query[M](ctx, may).WhereIn("ulid", ulids).OrderBy("id"), lock).Get(ctx)
	found := map[string]*M{}
	for i := range rows {
		var ulid string
		switch row := any(&rows[i]).(type) {
		case *models.Dataset:
			ulid = row.ULID
		case *models.Widget:
			ulid = row.ULID
		case *models.Dashboard:
			ulid = row.ULID
		}
		found[keys[ulid]] = &rows[i]
	}

	return found, err
}

func place[M any](now *M, ulid func(*M) string, n int) (*target[M], string) {
	if now == nil {
		return &target[M]{}, fmt.Sprintf("%026d", n+1)
	}

	return &target[M]{now: now, next: *now}, ulid(now)
}

// review decides what happens to one thing. What somebody changed here is never written
// over, and neither is what the member may only read.
func review[M any](w *work, to *target[M], known resource, at permissions.Place, define func(*M) error,
	state func(*M) (string, error), changes func(now, next *M) ([]string, error),
) error {
	entry := to.entry
	entry.Changes = []string{}
	conflict := func(reason string) {
		entry.Status, entry.Reason, w.plan.CanApply = Conflict, &reason, false
	}
	w.plan.Entries = append(w.plan.Entries, entry)

	defined := define(&to.next)
	if refused, ok := errors.AsType[*failure.Error](defined); ok {
		reason := "invalid_definition"
		if told, ok := inside(refused.Details, "reason").(string); ok {
			reason = told
		}
		conflict(reason)
		entry.ErrorCode = &refused.Code

		return nil
	}
	if defined != nil {
		return defined
	}
	if to.now == nil {
		entry.Status = Created
		if known.ULID != "" {
			conflict("missing_resource")
		}

		return nil
	}

	var err error
	if entry.Changes, err = changes(to.now, &to.next); err != nil {
		return err
	}
	if len(entry.Changes) == 0 {
		entry.Status = Unchanged

		return nil
	}
	entry.Status = Updated
	before, err := state(to.now)
	if err != nil {
		return err
	}
	if before != known.State {
		conflict("local_changes")
	} else if !w.may.EditContent(at) {
		conflict("read_only")
	}

	return nil
}

func (w *work) unmanaged(kind Kind, known map[string]resource, name func(key string) (string, bool)) {
	for _, key := range sorted(known) {
		if name, ok := name(key); ok {
			w.plan.Entries = append(w.plan.Entries, &Entry{Kind: kind, Key: key, Name: name, Status: Unmanaged, Changes: []string{}})
		}
	}
}

func (w *work) defineModel(entry Model) func(*models.Dataset) error {
	return func(dataset *models.Dataset) error {
		source := w.sources[entry.Source]
		if dataset.ID != 0 && dataset.DataSourceID != source.ID {
			return refuse("source_change_unsupported", "")
		}
		dataset.Name, dataset.Description, dataset.Status, dataset.DataSourceID = entry.Name, entry.Description, entry.Status, source.ID
		definition, err := ordered.Decode(entry.Definition)
		if err != nil {
			return err
		}

		return semantic.Define(dataset, definition, source.Engine)
	}
}

func (w *work) defineWidget(ctx context.Context, entry Widget) func(*models.Widget) error {
	return func(to *models.Widget) error {
		source := w.sources[entry.Source]
		to.Name, to.Description = entry.Name, entry.Description
		var dataset *models.Dataset
		if entry.Model != nil {
			dataset = &w.models[*entry.Model].next
			if dataset.Definition == "" || dataset.DataSourceID != source.ID {
				return refuse("invalid_definition", "model") // the entry of the model says why
			}
		}
		spec, err := w.ulids.Spec(entry.Spec)
		if err != nil {
			return err
		}

		return boards.Define(ctx, to, entry.Kind, spec, dataset, source)
	}
}

func (w *work) defineBoard(entry Board) func(*models.Dashboard) error {
	return func(board *models.Dashboard) error {
		board.Name, board.Description, board.RefreshIntervalS = entry.Name, entry.Description, entry.RefreshIntervalS
		written, err := w.ulids.Layout(entry.Layout)
		if err != nil {
			return err
		}
		layout, err := dashboard.ParseLayout(written)
		if err != nil {
			return err
		}
		chosen, err := w.ulids.Filters(entry.Filters)
		if err != nil {
			return err
		}
		filters, err := dashboard.ParseFilters(chosen)
		if err != nil {
			return err
		}
		if err := boards.Arrange(board, &layout, filters); err != nil {
			return err
		}
		// Reading a layout leaves out what makes no sense. Whoever wrote the package by hand
		// has to know that a card would be lost.
		if err := complete(board.Layout, written); err != nil {
			return err
		}

		return complete(board.Filters, chosen)
	}
}

func complete(stored string, sent any) error {
	kept, err := hash(stored)
	if err != nil {
		return err
	}
	whole, err := ordered.Hash(sent)
	if err == nil && kept != whole {
		return refuse("invalid_layout", "")
	}

	return err
}

func hash(stored string) (string, error) {
	tree, err := ordered.Decode([]byte(stored))
	if err != nil {
		return "", err
	}

	return ordered.Hash(tree)
}

// sign gives the token of a review: it is good for this plan only, and only while what the
// plan was made of stays the same.
func (w *work) sign(ctx context.Context, secret []byte) (string, error) {
	document, err := w.Document.canonical()
	if err != nil {
		return "", err
	}
	entries, err := json.Marshal(w.plan.Entries, json.Deterministic(true))
	if err != nil {
		return "", err
	}
	signed := []any{"solution", tenant.Organization(ctx).ID, w.Key, string(document), string(entries)}
	for _, key := range sorted(w.sources) {
		fingerprint, err := rowaccess.Fingerprint(w.sources[key])
		if err != nil {
			return "", err
		}
		signed = append(signed, key, w.sources[key].ID, fingerprint)
	}
	if w.stored != nil {
		signed = append(signed, w.stored.Resources)
	}
	for _, entry := range w.Document.Models {
		if signed, err = appendState(signed, w.models[entry.Key].now, stateOfModel); err != nil {
			return "", err
		}
	}
	for _, entry := range w.Document.Widgets {
		if signed, err = appendState(signed, w.widgets[entry.Key].now, stateOfWidget); err != nil {
			return "", err
		}
	}
	for _, entry := range w.Document.Dashboards {
		if signed, err = appendState(signed, w.boards[entry.Key].now, stateOfBoard); err != nil {
			return "", err
		}
	}
	message, err := json.Marshal(signed)
	if err != nil {
		return "", err
	}
	mac := hmac.New(sha256.New, secret)
	mac.Write(message)

	return hex.EncodeToString(mac.Sum(nil)), nil
}

func appendState[M any](signed []any, now *M, state func(*M) (string, error)) ([]any, error) {
	if now == nil {
		return append(signed, nil), nil
	}
	current, err := state(now)

	return append(signed, current), err
}

func (w *work) write(ctx context.Context) error {
	for _, key := range sorted(w.maps) {
		if err := tenant.Create(ctx, w.maps[key]); err != nil {
			return err
		}
		w.ulids.Maps[key] = w.maps[key].ULID
	}
	// The dashboards come first, still empty, for the widgets lead to them.
	for _, entry := range w.Document.Dashboards {
		to := w.boards[entry.Key]
		if to.now != nil {
			continue
		}
		// The events to show are chosen in each organization.
		created := models.Dashboard{Name: entry.Name, Description: entry.Description, Timelines: new("[]"), CollectionID: w.Collection, ThemeID: w.Document.themes[entry.Key]}
		if err := boards.Create(ctx, &created); err != nil {
			return err
		}
		to.now, to.next, w.ulids.Boards[entry.Key] = &created, created, created.ULID
	}
	for _, entry := range w.Document.Models {
		to := w.models[entry.Key]
		var err error
		switch to.entry.Status {
		case Created:
			to.next.CollectionID = w.Collection
			err = semantic.Create(ctx, &to.next)
			w.ulids.Models[entry.Key] = to.next.ULID
		case Updated:
			err = semantic.Save(ctx, to.now, &to.next)
		}
		if err != nil {
			return err
		}
	}
	for _, entry := range w.Document.Widgets {
		to := w.widgets[entry.Key]
		if to.entry.Status == Unchanged {
			continue
		}
		if err := w.defineWidget(ctx, entry)(&to.next); err != nil {
			return err
		}
		var err error
		if to.now == nil {
			to.next.CollectionID = w.Collection
			err = boards.CreateWidget(ctx, &to.next)
			w.ulids.Widgets[entry.Key] = to.next.ULID
		} else {
			err = boards.SaveWidget(ctx, to.now, &to.next)
		}
		if err != nil {
			return err
		}
	}
	for _, entry := range w.Document.Dashboards {
		to := w.boards[entry.Key]
		if to.entry.Status == Unchanged {
			continue
		}
		if err := w.defineBoard(entry)(&to.next); err != nil {
			return err
		}
		if err := boards.Save(ctx, to.now, &to.next); err != nil {
			return err
		}
	}

	return nil
}

// remember keeps what is in the organization now, for the next version of the package.
func (w *work) remember(ctx context.Context) error {
	for _, known := range []*map[string]resource{&w.installed.Models, &w.installed.Widgets, &w.installed.Dashboards} {
		if *known == nil {
			*known = map[string]resource{}
		}
	}
	if len(w.Document.Maps) > 0 {
		w.installed.Maps = w.ulids.Maps
	}
	for _, entry := range w.Document.Models {
		state, err := stateOfModel(&w.models[entry.Key].next)
		if err != nil {
			return err
		}
		w.installed.Models[entry.Key] = resource{w.ulids.Models[entry.Key], state}
	}
	for _, entry := range w.Document.Widgets {
		state, err := stateOfWidget(&w.widgets[entry.Key].next)
		if err != nil {
			return err
		}
		w.installed.Widgets[entry.Key] = resource{w.ulids.Widgets[entry.Key], state}
	}
	for _, entry := range w.Document.Dashboards {
		state, err := stateOfBoard(&w.boards[entry.Key].next)
		if err != nil {
			return err
		}
		w.installed.Dashboards[entry.Key] = resource{w.ulids.Boards[entry.Key], state}
	}
	written, err := json.Marshal(w.installed, json.Deterministic(true))
	if err != nil {
		return err
	}
	if w.stored == nil {
		return tenant.Create(ctx, &models.SolutionInstallation{Key: w.Key, Resources: string(written)})
	}

	return model.Update(ctx, w.stored, db.Values{"resources": string(written)})
}

// The state is of what a package writes and nothing more. Filing a dashboard in a
// collection or copying a model is not an edit that the next version would undo.

func stateOfModel(d *models.Dataset) (string, error) {
	return ordered.Hash([]any{d.Name, text(d.Description), d.DataSourceID, d.DefinitionHash, d.Status})
}

func stateOfWidget(w *models.Widget) (string, error) {
	return ordered.Hash([]any{w.Name, text(w.Description), w.DataSourceID, number(w.DatasetID), w.Kind, w.SpecHash})
}

func stateOfBoard(d *models.Dashboard) (string, error) {
	layout, err := hash(d.Layout)
	if err != nil {
		return "", err
	}
	filters, err := hash(d.Filters)
	if err != nil {
		return "", err
	}

	return ordered.Hash([]any{d.Name, text(d.Description), layout, filters, number(d.RefreshIntervalS)})
}

func text(value *string) any {
	if value == nil {
		return nil
	}

	return *value
}

func number(value *int64) any {
	if value == nil {
		return nil
	}

	return *value
}

func changesOfModel(now, next *models.Dataset) ([]string, error) {
	changed, err := described(now.Name, next.Name, now.Description, next.Description), error(nil)
	if now.DefinitionHash != next.DefinitionHash {
		parts, more := []string{"fields", "metrics", "tables", "joins", "sql", "params"}, []string(nil)
		if more, err = differences(now.Definition, next.Definition, parts, "definition"); err != nil {
			return nil, err
		}
		changed = append(changed, more...)
	}

	return appendIf(changed, now.Status != next.Status, "status"), nil
}

func changesOfWidget(now, next *models.Widget) ([]string, error) {
	changed := described(now.Name, next.Name, now.Description, next.Description)
	changed = appendIf(changed, now.Kind != next.Kind, "kind")
	changed = appendIf(changed, number(now.DatasetID) != number(next.DatasetID), "model")
	if now.SpecHash != next.SpecHash {
		more, err := differences(now.Spec, next.Spec, []string{"sql", "query", "pivot", "map", "display", "params", "limit"}, "display")
		if err != nil {
			return nil, err
		}
		changed = append(changed, more...)
	}

	return appendIf(changed, now.DataSourceID != next.DataSourceID, "source"), nil
}

func changesOfBoard(now, next *models.Dashboard) ([]string, error) {
	changed := described(now.Name, next.Name, now.Description, next.Description)
	for _, part := range []struct{ name, now, next string }{{"layout", now.Layout, next.Layout}, {"filters", now.Filters, next.Filters}} {
		before, err := hash(part.now)
		if err != nil {
			return nil, err
		}
		after, err := hash(part.next)
		if err != nil {
			return nil, err
		}
		changed = appendIf(changed, before != after, part.name)
	}

	return appendIf(changed, number(now.RefreshIntervalS) != number(next.RefreshIntervalS), "refresh"), nil
}

func described(name, nextName string, about, nextAbout *string) []string {
	changed := appendIf([]string{}, name != nextName, "name")

	return appendIf(changed, text(about) != text(nextAbout), "description")
}

func appendIf(changed []string, is bool, name string) []string {
	if is {
		return append(changed, name)
	}

	return changed
}

// differences names the parts that are not the same. What has no name of its own goes by
// the name rest.
func differences(now, next string, parts []string, rest string) ([]string, error) {
	before, err := ordered.Decode([]byte(now))
	if err != nil {
		return nil, err
	}
	after, err := ordered.Decode([]byte(next))
	if err != nil {
		return nil, err
	}
	names := map[string]bool{}
	for _, tree := range []any{before, after} {
		for name := range ordered.Entries(tree) {
			names[name] = true
		}
	}
	var changed []string
	add := func(part, name string) error {
		a, err := ordered.Hash(inside(before, part))
		if err != nil {
			return err
		}
		b, err := ordered.Hash(inside(after, part))
		if err == nil && a != b && !slices.Contains(changed, name) {
			changed = append(changed, name)
		}

		return err
	}
	for _, part := range parts {
		if err := add(part, part); err != nil {
			return nil, err
		}
		delete(names, part)
	}
	for _, part := range sorted(names) {
		if err := add(part, rest); err != nil {
			return nil, err
		}
	}

	return changed, nil
}

// ModelKey is what a model is called in the packages that it is in.
func ModelKey(dataset *models.Dataset) string { return short(dataset.Slug) }

// ModelsOf are the ULIDs of the models that some installations made, by the key of each one.
func ModelsOf(ctx context.Context, installations []string) (map[string]map[string]string, error) {
	found, err := tenant.Query[models.SolutionInstallation](ctx).WhereIn("key", installations).Get(ctx)
	if err != nil {
		return nil, err
	}
	made := map[string]map[string]string{}
	for _, one := range found {
		var installed resources
		if err := json.Unmarshal([]byte(one.Resources), &installed); err != nil {
			return nil, err
		}
		made[one.Key] = map[string]string{}
		for key, model := range installed.Models {
			made[one.Key][key] = model.ULID
		}
	}

	return made, nil
}
