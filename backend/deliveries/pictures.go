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

	"go.laravel.com/date"

	"app/services"
)

// PicturesPath is where Slack brings the pictures of a message from.
const PicturesPath = "/api/public/v1/pictures/"

// share keeps a picture, and gives an address that nobody can guess.
func share(ctx context.Context, picture []byte) (string, error) {
	token := rand.Text()
	path := pictureFile(ctx, token)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}
	if err := os.WriteFile(path, picture, 0o600); err != nil {
		return "", err
	}
	now := date.Now(ctx)

	return services.From(ctx).Settings.URL + PicturesPath + token, os.Chtimes(path, now, now)
}

// Picture is where one is that is still there for who has its address, or fs.ErrNotExist.
func Picture(ctx context.Context, token string) (string, error) {
	path := pictureFile(ctx, token)
	info, err := os.Stat(path)
	if err == nil && isOver(ctx, info) {
		err = fs.ErrNotExist
	}

	return path, err
}

// isOver is about the time that a picture has. Slack keeps its own copy of the ones it shows.
func isOver(ctx context.Context, picture fs.FileInfo) bool {
	return date.Now(ctx).Sub(picture.ModTime()) >= services.From(ctx).Settings.Pictures.Age
}

// pictureFile has a name that does not give the address away.
func pictureFile(ctx context.Context, token string) string {
	sum := sha256.Sum256([]byte(token))

	return filepath.Join(services.From(ctx).Settings.Pictures.Directory, hex.EncodeToString(sum[:])+".png")
}

// PrunePictures deletes the old ones.
func PrunePictures(ctx context.Context) error {
	directory := services.From(ctx).Settings.Pictures.Directory
	files, err := os.ReadDir(directory)
	if err != nil {
		return ignoreAbsent(err)
	}
	for _, file := range files {
		info, wrong := file.Info()
		if wrong == nil && isOver(ctx, info) {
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
