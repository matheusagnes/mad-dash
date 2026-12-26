package engine

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strings"

	"github.com/duckdb/duckdb-go/v2"
)

// Store is a bucket that speaks S3, where the files of the lakes are instead of the disk. Their
// catalogs, and what arrives, stay on the disk. Whoever installs chooses it, and nobody else.
type Store struct {
	Bucket string
	Prefix string // without a slash at the ends
	// Endpoint is host:port. Without one it is Amazon.
	Endpoint string
	Plain    bool // http
	Region   string
	Key      string
	Secret   string
	CA       string // a file, for a server with a certificate of its own
	// Owner is the installation that writes in this folder of the bucket, and nobody else does. From is
	// the one that had it before, when this one takes its place.
	Owner string
	From  string
}

// StoreVariables are the ones that ReadStore reads. The engine gets nothing else from around it.
var StoreVariables = []string{"MD_LAKE_S3_BUCKET", "MD_LAKE_S3_PREFIX", "MD_LAKE_S3_ENDPOINT", "MD_LAKE_S3_REGION", "MD_LAKE_S3_KEY_ID", "MD_LAKE_S3_SECRET", "MD_LAKE_S3_CA", "MD_LAKE_S3_TAKE_FROM", OwnerVariable}

// OwnerVariable is not a setting: the program of the installation tells it to its engines.
const OwnerVariable = "MD_LAKE_S3_OWNER"

var (
	safeBucket = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$`)
	// Nothing that means something in a pattern of paths.
	safePrefix = regexp.MustCompile(`^[0-9A-Za-z_-]+(/[0-9A-Za-z_-]+)*$`)
	safeRegion = regexp.MustCompile(`^[0-9a-z-]+$`)
	safeHost   = regexp.MustCompile(`^[0-9A-Za-z.-]+(:[0-9]+)?$`)
)

// ReadStore gives nothing when there is no bucket: the files are on the disk.
func ReadStore(get func(string) string) (*Store, error) {
	s := &Store{
		Bucket: get("MD_LAKE_S3_BUCKET"), Prefix: strings.Trim(get("MD_LAKE_S3_PREFIX"), "/"), Region: get("MD_LAKE_S3_REGION"),
		Key: get("MD_LAKE_S3_KEY_ID"), Secret: get("MD_LAKE_S3_SECRET"), CA: get("MD_LAKE_S3_CA"),
		Owner: get(OwnerVariable), From: get("MD_LAKE_S3_TAKE_FROM"),
	}
	if s.Bucket == "" {
		return nil, nil
	}
	if !safeBucket.MatchString(s.Bucket) {
		return nil, errors.New("MD_LAKE_S3_BUCKET is not the name of a bucket")
	}
	if s.Prefix != "" && !safePrefix.MatchString(s.Prefix) {
		return nil, errors.New("MD_LAKE_S3_PREFIX may only have letters, numbers, -, _ and /")
	}
	if s.Key == "" || s.Secret == "" {
		return nil, errors.New("MD_LAKE_S3_KEY_ID and MD_LAKE_S3_SECRET are needed with a bucket")
	}
	if endpoint := get("MD_LAKE_S3_ENDPOINT"); endpoint != "" {
		// What is wrong with it is not repeated: people paste a key in the wrong place.
		where, err := url.Parse(endpoint)
		if err != nil || where.Scheme != "https" && where.Scheme != "http" || !safeHost.MatchString(where.Host) ||
			where.User != nil || strings.Trim(where.Path, "/") != "" || where.RawQuery != "" {
			return nil, errors.New("MD_LAKE_S3_ENDPOINT is an address like https://storage.example.com, without the bucket")
		}
		s.Endpoint, s.Plain = where.Host, where.Scheme == "http"
	} else if s.Region == "" {
		return nil, errors.New("MD_LAKE_S3_REGION is needed without MD_LAKE_S3_ENDPOINT")
	}
	if s.Region == "" {
		s.Region = "us-east-1"
	}
	if !safeRegion.MatchString(s.Region) {
		return nil, errors.New("MD_LAKE_S3_REGION is not the name of a region")
	}
	if s.CA != "" {
		if _, err := os.Stat(s.CA); err != nil {
			return nil, fmt.Errorf("MD_LAKE_S3_CA: %w", err)
		}
	}

	return s, nil
}

const remote = "s3://"

// files is the folder of a lake in the bucket.
func (s *Store) files(lake string) string { return s.root() + lake + "/" }

func (s *Store) root() string {
	if s.Prefix == "" {
		return remote + s.Bucket + "/"
	}

	return remote + s.Bucket + "/" + s.Prefix + "/"
}

// claim is before anything is written or deleted there. A copy of an installation, such as a backup
// that somebody restored beside it, has the same lakes with older catalogs, and would delete the
// files that they do not know.
func (s *Store) claim(ctx context.Context, conn *sql.Conn) error {
	if s.Owner == "" {
		return errors.New("nobody said which installation this is")
	}
	mark := s.root() + "mad-lake.json"
	if err := s.trust(ctx, conn, "mark", mark); err != nil {
		return err
	}
	// A path without a pattern is given back by glob even when nothing is there.
	there, err := count(ctx, conn, "SELECT count(*) FROM glob("+quoted(mark+"*")+") WHERE file = "+quoted(mark))
	if err != nil {
		return err
	}
	if there > 0 {
		var owner string
		if err := conn.QueryRowContext(ctx, "SELECT installation FROM read_json("+quoted(mark)+", columns = {installation: 'VARCHAR'})").Scan(&owner); err != nil {
			return err
		}
		if owner != s.Owner && owner != s.From {
			return refuse("The files of the bucket are of another installation, %s. If it does not exist any more, start this one with MD_LAKE_S3_TAKE_FROM=%[1]s. If it does, use another prefix.", owner)
		}
		if owner == s.Owner {
			return nil
		}
	}

	return run(ctx, conn, "COPY (SELECT "+quoted(s.Owner)+" AS installation) TO "+quoted(mark)+" (FORMAT json)")
}

// ofTheSystem has the certificates that everybody trusts, in the image of the engine.
const ofTheSystem = "/etc/ssl/certs/ca-certificates.crt"

func (s *Store) settings() []string {
	// Without GLOBAL they are only of the connection that says it, and a reader has several.
	settings := []string{"SET allow_persistent_secrets = false", "LOAD httpfs", "SET GLOBAL enable_server_cert_verification = true"}
	if s.Plain {
		return settings
	}
	certificates := s.CA
	if certificates == "" {
		certificates = ofTheSystem
	}

	// DuckDB reads them again after it was closed to the rest of the disk.
	return append(settings, "SET GLOBAL ca_cert_file = "+quoted(certificates), "SET allowed_paths = ["+quoted(certificates)+"]")
}

// trust gives DuckDB the key, for one place.
func (s *Store) trust(ctx context.Context, conn *sql.Conn, name, place string) error {
	if _, err := conn.ExecContext(ctx, s.secret(name, place)); err != nil {
		// DuckDB repeats a part of the statement.
		kind := "unknown"
		if failed, ok := errors.AsType[*duckdb.Error](err); ok {
			kind = fmt.Sprint(failed.Type)
		}

		return fmt.Errorf("DuckDB did not take the key of the store (error of type %s)", kind)
	}

	return nil
}

// secret is the statement with the key. It is never in an error.
func (s *Store) secret(name, place string) string {
	where := ", URL_STYLE 'vhost'"
	if s.Endpoint != "" {
		where = ", URL_STYLE 'path', ENDPOINT " + quoted(s.Endpoint)
	}

	return fmt.Sprintf("CREATE SECRET %s (TYPE s3, PROVIDER config, KEY_ID %s, SECRET %s, REGION %s, USE_SSL %t%s, SCOPE %s)",
		name, quoted(s.Key), quoted(s.Secret), quoted(s.Region), !s.Plain, where, quoted(place))
}

// hidden takes the keys out of a message. The store may repeat the one that it refused.
func (s *Store) hidden(message string) string {
	if s == nil {
		return message
	}

	return strings.NewReplacer(s.Secret, "", s.Key, "").Replace(message)
}
