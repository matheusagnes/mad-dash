package posting

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/connectors"
	"app/customers"
	"app/engine/media"
	"app/engine/social"
	"app/models"
	"app/services"
	"app/tenant"
)

const (
	// FilesPath is where the networks bring the files from.
	FilesPath = "/api/public/v1/posts/files/"
	// fetching is for how long they may. The ones that say take up to a day with what is in line.
	fetching = 24 * time.Hour
	// maxPicture is what is read to memory.
	maxPicture = 40 << 20
	// forgotten is how old a file that is in no post has to be to go away.
	forgotten = 60 * 24 * time.Hour
)

func Files(ctx context.Context) *model.Builder[models.PostFile] {
	return customers.Known(ctx, tenant.Query[models.PostFile](ctx))
}

func FindFile(ctx context.Context, ulid string) (*models.PostFile, error) {
	found, err := Files(ctx).WhereEq("ulid", ulid).First(ctx)

	return &found, err
}

func where(ctx context.Context, ulid string) string {
	return filepath.Join(services.From(ctx).Settings.Posts.Directory, filepath.Base(ulid))
}

// PathOf is where the content of a file is.
func PathOf(ctx context.Context, file *models.PostFile) string { return where(ctx, file.ULID) }

func opens(ctx context.Context, file *models.PostFile) func() (io.ReadSeekCloser, error) {
	path := where(ctx, file.ULID)

	return func() (io.ReadSeekCloser, error) { return os.Open(path) }
}

// Keep takes a picture or a video in, by what it is and not by what its name says. What the person
// who took it did not mean to send, as the place, stays out: a picture is written again, and a video
// loses what is written beside its sound and pictures.
func Keep(ctx context.Context, name, origin string, customer *int64, from io.Reader) (*models.PostFile, error) {
	settings := services.From(ctx).Settings.Posts
	if err := os.MkdirAll(settings.Directory, 0o700); err != nil {
		return nil, err
	}
	file := &models.PostFile{ULID: models.NewULID(ctx), CustomerID: customer, Name: short(strings.TrimSpace(name), 200), Origin: origin, CreatedBy: tenant.Author(ctx)}
	path := where(ctx, file.ULID)
	written, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	isKept := false
	defer func() {
		written.Close()
		if !isKept {
			os.Remove(path)
		}
	}()
	size, err := io.Copy(written, io.LimitReader(from, settings.FileBytes+1))
	if err != nil {
		return nil, err
	}
	if size > settings.FileBytes {
		return nil, api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "The file is too large.", map[string][]string{"file": {"max"}})
	}
	head := make([]byte, 12)
	if _, err := written.ReadAt(head, 0); err != nil {
		return nil, refuse("file", "type", "The file is not a picture or a video.")
	}
	if string(head[4:8]) == "ftyp" {
		clip, err := media.Video(written, size)
		if err != nil {
			return nil, err
		}
		file.Kind, file.Type, file.Width, file.Height, file.Seconds = social.Video, clip.Type, clip.Width, clip.Height, clip.Seconds
	} else {
		if size > maxPicture {
			return nil, refuse("file", "max", "The picture is too large.")
		}
		content := make([]byte, size)
		if _, err := written.ReadAt(content, 0); err != nil && !errors.Is(err, io.EOF) {
			return nil, err
		}
		photo, err := media.Photo(content)
		if err != nil {
			return nil, err
		}
		file.Kind, file.Type, file.Width, file.Height = social.Image, photo.Type, photo.Width, photo.Height
		if err := written.Truncate(0); err != nil {
			return nil, err
		}
		if _, err := written.WriteAt(photo.Content, 0); err != nil {
			return nil, err
		}
	}
	hash := sha256.New()
	if _, err := written.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	if file.Bytes, err = io.Copy(hash, written); err != nil {
		return nil, err
	}
	file.Digest = hex.EncodeToString(hash.Sum(nil))
	err = db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		total, err := tenant.Query[models.PostFile](ctx).Sum[int64](ctx, "bytes")
		if err != nil {
			return err
		}
		if total+file.Bytes > settings.Space {
			return api.Fail(http.StatusUnprocessableEntity, api.PostNoSpace, "There is no space left for files of posts. Delete the ones that nobody uses.", map[string]int64{"bytes": settings.Space})
		}

		return tenant.Create(ctx, file)
	})
	isKept = err == nil

	return file, err
}

// Forget deletes a file that is in no post.
func Forget(ctx context.Context, file *models.PostFile) error {
	return db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		used, err := usedFiles(ctx)
		if err != nil {
			return err
		}
		if used[file.ULID] {
			return api.Fail(http.StatusConflict, api.PostIsOut, "A post has this file.")
		}
		if _, err := tenant.Query[models.PostFile](ctx).WhereEq("id", file.ID).Delete(ctx); err != nil {
			return err
		}

		return db.AfterCommit(ctx, func(ctx context.Context) error { return discard(where(ctx, file.ULID)) })
	})
}

func usedFiles(ctx context.Context) (map[string]bool, error) {
	posts, err := tenant.Query[models.Post](ctx).Pluck[db.JSON[[]models.PostMedia]](ctx, "files")
	used := map[string]bool{}
	for _, files := range posts {
		for _, one := range files.V {
			used[one.File] = true
		}
	}

	return used, err
}

func discard(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}

	return nil
}

// address lets a network bring a file for a while, and nothing else.
func address(ctx context.Context, file *models.PostFile) string {
	return services.From(ctx).Settings.URL + Address(ctx, file, fetching)
}

// Address opens a file to anybody for a while, on this server.
func Address(ctx context.Context, file *models.PostFile, lasts time.Duration) string {
	until := strconv.FormatInt(date.Now(ctx).Add(lasts).Unix(), 10)
	ending := ".jpg"
	if file.Kind == social.Video {
		ending = ".mp4"
	}

	return FilesPath + file.ULID + "-" + until + "-" + sign(ctx, file.ULID, until) + ending
}

func sign(ctx context.Context, ulid, until string) string {
	sum := hmac.New(sha256.New, []byte(services.From(ctx).Settings.Key))
	fmt.Fprintf(sum, "post-file|%s|%s", ulid, until)

	return hex.EncodeToString(sum.Sum(nil))
}

// Fetched is the file that somebody asks for with one of our addresses.
func Fetched(ctx context.Context, name string) (path, kind string, err error) {
	name, _, _ = strings.Cut(name, ".")
	parts := strings.Split(name, "-")
	if len(parts) != 3 || !hmac.Equal([]byte(parts[2]), []byte(sign(ctx, parts[0], parts[1]))) {
		return "", "", api.NotFound()
	}
	until, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || until < date.Now(ctx).Unix() {
		return "", "", api.NotFound()
	}
	file, err := tenant.Unscoped[models.PostFile]("the address was signed here for this one file").WhereEq("ulid", parts[0]).First(ctx)
	if err != nil {
		return "", "", err
	}

	return where(ctx, file.ULID), file.Type, nil
}

// FromLibrary copies a file that somebody chose in their own library.
func FromLibrary(ctx context.Context, login *models.PostLogin, id, name, kind string, customer *int64) (*models.PostFile, error) {
	library := social.FindLibrary(login.Service)
	if library == nil {
		return nil, api.NotFound()
	}
	s, _, err := enter(ctx, login, "")
	if err != nil {
		return nil, explained(ctx, login, err)
	}
	call, err := library.From(ctx, s, id, kind)
	if err != nil {
		return nil, explained(ctx, login, err)
	}
	reading, writing := io.Pipe()
	done := make(chan struct{})
	go func() {
		defer close(done)
		writing.CloseWithError(s.Bring(ctx, call, writing))
	}()
	file, err := Keep(ctx, name, library.Name, customer, reading)
	reading.Close()
	<-done
	if err != nil {
		return nil, explained(ctx, login, err)
	}

	return file, nil
}

// explained is what the studio hears of an error of a service, which may be of the login itself.
func explained(ctx context.Context, login *models.PostLogin, err error) error {
	return errors.Join(connectors.Explain(err), problem(ctx, login, err))
}

// Library lists what somebody has in theirs.
func Library(ctx context.Context, login *models.PostLogin, words, page string) (*social.Shelf, error) {
	library := social.FindLibrary(login.Service)
	if library == nil {
		return nil, api.NotFound()
	}
	s, _, err := enter(ctx, login, "")
	if err != nil {
		return nil, explained(ctx, login, err)
	}
	shelf, err := library.List(ctx, s, words, page)
	if err != nil {
		return nil, explained(ctx, login, err)
	}

	return shelf, nil
}

// Prune deletes the files that nobody used for a long time, and what has no row.
func Prune(ctx context.Context) error {
	now := date.Now(ctx)
	if _, err := tenant.Unscoped[models.PostHandshake]("only the ones that are over").Where("expires_at", "<", now).Delete(ctx); err != nil {
		return err
	}
	directory := services.From(ctx).Settings.Posts.Directory
	// The files are listed before the rows: one that appears between the two has its row.
	entries, err := os.ReadDir(directory)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}

		return err
	}
	organizations, err := model.Query[models.Organization]().Pluck[int64](ctx, "id")
	if err != nil {
		return err
	}
	for _, id := range organizations {
		ctx, err := within(ctx, id)
		if db.IsNotFound(err) {
			continue
		}
		if err != nil {
			return err
		}
		old, err := tenant.Query[models.PostFile](ctx).Where("created_at", "<", now.Add(-forgotten)).Get(ctx)
		if err != nil {
			return err
		}
		for i := range old {
			var refused *api.Error
			if err := Forget(ctx, &old[i]); err != nil && !errors.As(err, &refused) {
				return err
			}
		}
	}
	known, err := tenant.Unscoped[models.PostFile]("the files of every organization are in one place").Pluck[string](ctx, "ulid")
	if err != nil {
		return err
	}
	var failed []error
	for _, entry := range entries {
		info, err := entry.Info()
		// One that is arriving has no row yet.
		if err == nil && now.Sub(info.ModTime()) > 24*time.Hour && !slices.Contains(known, entry.Name()) {
			failed = append(failed, discard(filepath.Join(directory, entry.Name())))
		}
	}

	return errors.Join(failed...)
}
