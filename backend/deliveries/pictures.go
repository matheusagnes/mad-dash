package deliveries

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"go.laravel.com/date"

	"app/services"
)

// PicturesPath is where Slack brings the pictures of a message from.
const PicturesPath = "/api/public/v1/pictures/"

// pictureAge is for how long one is there. Slack keeps its own copy of the ones that it shows.
const pictureAge = 7 * 24 * time.Hour

// share keeps a picture, and gives an address that nobody can guess.
func share(ctx context.Context, picture []byte) (string, error) {
	token := rand.Text()
	path := PictureFile(ctx, token)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}
	if err := os.WriteFile(path, picture, 0o600); err != nil {
		return "", err
	}
	now := date.Now(ctx)

	return services.From(ctx).Settings.URL + PicturesPath + token, os.Chtimes(path, now, now)
}

// PictureFile is where a picture is, if it exists. Its name does not give the address away.
func PictureFile(ctx context.Context, token string) string {
	sum := sha256.Sum256([]byte(token))

	return filepath.Join(services.From(ctx).Settings.Pictures, hex.EncodeToString(sum[:])+".png")
}

// PrunePictures deletes the old ones.
func PrunePictures(ctx context.Context) error {
	directory := services.From(ctx).Settings.Pictures
	files, err := os.ReadDir(directory)
	if err != nil {
		return ignoreAbsent(err)
	}
	for _, file := range files {
		info, wrong := file.Info()
		if wrong == nil && date.Now(ctx).Sub(info.ModTime()) >= pictureAge {
			wrong = os.Remove(filepath.Join(directory, file.Name()))
		}
		err = errors.Join(err, ignoreAbsent(wrong))
	}

	return err
}

func ignoreAbsent(err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}

	return err
}
