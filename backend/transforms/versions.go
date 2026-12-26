package transforms

import (
	"context"
	"encoding/json/v2"
	"slices"

	"app/engine/lake"
	"app/engine/modelcode"
	"app/models"
	"app/tenant"
	"app/versions"
)

// Saved is what a version keeps of a transform.
type Saved struct {
	SQL           *string      `json:"sql"`
	Code          *string      `json:"code"`
	Reads         []string     `json:"reads"` // that the code reads
	DatasetULID   *string      `json:"datasetUlid"`
	Question      *string      `json:"question"`
	Mode          string       `json:"mode"`
	ChangedColumn *string      `json:"changedColumn"`
	Overlap       int64        `json:"overlap"`
	Key           []string     `json:"key"`
	Tags          []string     `json:"tags"`
	Checks        []lake.Check `json:"checks"`
}

// remember stores what a transform is now as its next version, when it is not what it was.
func remember(ctx context.Context, made, before *models.Transform, restored *int64) error {
	var changed []modelcode.Change
	if before != nil {
		names := different(before, made)
		if len(names) == 0 && restored == nil {
			return nil
		}
		changed = []modelcode.Change{{Section: "transform", Changed: names}}
	}
	saved := Saved{
		SQL: made.SQL, Code: made.Code, Question: made.Question, Mode: made.Mode, ChangedColumn: made.ChangedColumn, Overlap: made.Overlap, Key: made.Key.V, Tags: made.Tags.V, Checks: made.Checks.V,
	}
	if made.Code != nil {
		saved.Reads = made.Reads.V
	}
	if made.DatasetID != nil {
		dataset, err := tenant.Query[models.Dataset](ctx).WhereEq("id", *made.DatasetID).First(ctx)
		if err != nil {
			return err
		}
		saved.DatasetULID = &dataset.ULID
	}
	body, err := json.Marshal(saved)
	if err != nil {
		return err
	}

	return versions.Add(ctx, &models.ContentVersion{
		SubjectType: models.TransformKind, SubjectID: made.ID, Name: made.Label, Description: made.Description, Body: string(body), RestoredFrom: restored,
	}, changed)
}

func different(a, b *models.Transform) []string {
	names := []string{}
	for name, same := range map[string]bool{
		"label": a.Label == b.Label, "description": equal(a.Description, b.Description),
		"query": equal(a.SQL, b.SQL) && equal(a.Question, b.Question) && equal(a.DatasetID, b.DatasetID) &&
			equal(a.Code, b.Code) && (a.Code == nil || slices.Equal(a.Reads.V, b.Reads.V)),
		"mode": a.Mode == b.Mode && equal(a.ChangedColumn, b.ChangedColumn) && a.Overlap == b.Overlap && slices.Equal(a.Key.V, b.Key.V),
		"tags": slices.Equal(a.Tags.V, b.Tags.V),
		"checks": slices.EqualFunc(a.Checks.V, b.Checks.V, func(a, b lake.Check) bool {
			return a.Kind == b.Kind && slices.Equal(a.Columns, b.Columns) && a.Limit == b.Limit && a.Holds == b.Holds
		}),
	} {
		if !same {
			names = append(names, name)
		}
	}
	slices.Sort(names)

	return names
}

// Read gives what a version kept.
func Read(version *models.ContentVersion) (*Saved, error) {
	saved := &Saved{}

	return saved, json.Unmarshal([]byte(version.Body), saved)
}

// Restore saves again what a transform was in a version. Dataset is the model of that time, for who may
// still see it, or nil for one made of SQL.
func Restore(ctx context.Context, source *models.DataSource, made *models.Transform, version *models.ContentVersion, dataset *models.Dataset, byService bool) error {
	saved, err := Read(version)
	if err != nil {
		return err
	}
	wish := &Wish{
		Label: version.Name, Description: version.Description, SQL: saved.SQL, Code: saved.Code, Reads: saved.Reads, ByService: byService, Dataset: dataset, Mode: saved.Mode,
		ChangedColumn: saved.ChangedColumn, Overlap: saved.Overlap, Key: saved.Key, Tags: saved.Tags, Checks: saved.Checks,
	}
	if saved.Question != nil {
		if wish.Question, err = decode(*saved.Question); err != nil {
			return err
		}
	}

	return edit(ctx, source, made, wish, &version.Version, nil)
}
