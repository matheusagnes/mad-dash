package spaces

import (
	"context"
	"maps"
	"slices"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/audit"
	"app/contentcode"
	"app/engine/modelcode"
	"app/models"
	"app/permissions"
	"app/tenant"
)

// Direction is where the changes go.
type Direction string

const (
	Home Direction = "home" // from the space to the organization
	Copy Direction = "copy" // what changed in the organization since, to the space
)

// Conflict is a file that changed in both sides.
type Conflict struct {
	File string `json:"file"`
	// Taken is when somebody chose the one that is brought. Otherwise the other one stays as it is.
	Taken bool `json:"taken"`
}

// Comparison is what bringing the changes would do.
type Comparison struct {
	Conflicts []Conflict        `json:"conflicts"`
	Plan      *contentcode.Plan `json:"plan"`
}

type side struct {
	ctx       context.Context
	now, then modelcode.Files
}

// change is what bringing takes from one side to the other.
type change struct {
	space    *models.Space
	from, to side
	files    []string // the ones that go
	// whole is the other side as it would be: only with all of it does what was deleted go too.
	whole modelcode.Files
	prune bool
	may   *permissions.Permissions
	Comparison
}

// Compare changes nothing. Take are the files with a conflict that go anyway.
func Compare(ctx context.Context, space *models.Space, to Direction, take []string) (*Comparison, error) {
	c, err := compare(ctx, space, to, take)
	if err != nil {
		return nil, err
	}

	return &c.Comparison, nil
}

func compare(ctx context.Context, space *models.Space, to Direction, take []string) (*change, error) {
	organization, err := model.Find[models.Organization](ctx, space.CopyID)
	if err != nil {
		return nil, err
	}
	home, there := side{ctx: ctx, then: space.Started.V.Home}, side{ctx: inside(ctx, &organization), then: space.Started.V.Copy}
	var broken []string
	if home.now, broken, err = written(home.ctx); err != nil {
		return nil, err
	}
	var brokenThere []string
	if there.now, brokenThere, err = written(there.ctx); err != nil {
		return nil, err
	}
	c := &change{space: space, from: there, to: home, Comparison: Comparison{Conflicts: []Conflict{}}}
	if to == Copy {
		c.from, c.to, broken = home, there, brokenThere
	}

	c.whole = maps.Clone(c.to.now)
	some := modelcode.Files{}
	for _, file := range slices.Sorted(maps.Keys(union(c.from.now, c.from.then))) {
		text, is := c.from.now[file]
		if before, was := c.from.then[file]; is == was && text == before {
			continue
		}
		other, there := c.to.now[file]
		if there == is && other == text {
			continue // somebody did the same there
		}
		if before, was := c.to.then[file]; there != was || other != before {
			taken := slices.Contains(take, file)
			c.Conflicts = append(c.Conflicts, Conflict{file, taken})
			if !taken {
				continue
			}
		}
		c.files = append(c.files, file)
		if is {
			c.whole[file], some[file] = text, text
		} else if there {
			delete(c.whole, file)
			c.prune = true
		}
	}
	if !c.prune {
		c.whole = some
	} else if len(broken) > 0 {
		// It would go too, as if somebody had deleted it.
		return nil, refuse("space_unreadable", "Something there cannot be read, so nothing can be deleted by this.")
	}
	if c.may, err = permissions.Of(c.to.ctx); err != nil {
		return nil, err
	}
	c.Plan, err = contentcode.NewPlan(c.to.ctx, c.may, c.whole, c.prune)

	return c, err
}

func union(a, b modelcode.Files) modelcode.Files {
	all := maps.Clone(a)
	if all == nil {
		all = modelcode.Files{}
	}
	maps.Copy(all, b)

	return all
}

// Bring applies what somebody saw with Compare, or nothing.
func Bring(ctx context.Context, space *models.Space, to Direction, take []string, options contentcode.Options) (*Comparison, error) {
	var c *change
	err := db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		// Somebody else may have brought them in the meantime.
		current, err := tenant.Query[models.Space](ctx).WhereEq("id", space.ID).First(ctx)
		if err != nil {
			return err
		}
		if c, err = compare(ctx, &current, to, take); err != nil {
			return err
		}
		options.Prune, options.Publish = c.prune, options.Publish || to == Copy
		if c.Plan, err = contentcode.Apply(c.to.ctx, c.may, c.whole, options); err != nil {
			return err
		}
		if c.to.now, _, err = written(c.to.ctx); err != nil {
			return err
		}
		c.settle()

		started := models.SpaceStart{Home: c.to.then, Copy: c.from.then}
		if to == Copy {
			started = models.SpaceStart{Home: c.from.then, Copy: c.to.then}
		}
		if err := model.Update(ctx, &current, db.Values{"started": db.NewJSON(started)}); err != nil {
			return err
		}

		return audit.Record(ctx, models.SpaceBrought, audit.OfOrganization(ctx), audit.Details{"space": current.Name, "to": string(to), "files": len(c.files)})
	})
	if err != nil {
		return nil, err
	}

	return &c.Comparison, nil
}

// settle says that both sides are the same now in what was brought, and in what is equal by itself.
func (c *change) settle() {
	c.from.then, c.to.then = union(c.from.then, nil), union(c.to.then, nil)
	for file := range union(union(c.from.now, c.to.now), union(c.from.then, c.to.then)) {
		text, is := c.from.now[file]
		other, there := c.to.now[file]
		if !slices.Contains(c.files, file) && (is != there || text != other) {
			continue
		}
		keep(c.from.then, file, text, is)
		keep(c.to.then, file, other, there)
	}
}

func keep(files modelcode.Files, file, text string, is bool) {
	if is {
		files[file] = text
	} else {
		delete(files, file)
	}
}
