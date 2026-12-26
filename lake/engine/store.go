package engine

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strings"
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
}

// StoreVariables are the ones that ReadStore reads. The engine gets nothing else from around it.
var StoreVariables = []string{"MD_LAKE_S3_BUCKET", "MD_LAKE_S3_PREFIX", "MD_LAKE_S3_ENDPOINT", "MD_LAKE_S3_REGION", "MD_LAKE_S3_KEY_ID", "MD_LAKE_S3_SECRET", "MD_LAKE_S3_CA"}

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
func (s *Store) files(lake string) string {
	parts := []string{s.Bucket, s.Prefix, lake}
	if s.Prefix == "" {
		parts = []string{s.Bucket, lake}
	}

	return remote + strings.Join(parts, "/") + "/"
}

func (s *Store) settings() []string {
	settings := []string{"SET allow_persistent_secrets = false", "LOAD httpfs", "SET enable_server_cert_verification = true"}
	if s.CA != "" {
		settings = append(settings, "SET ca_cert_file = "+quoted(s.CA))
	}

	return settings
}

// secret is the statement with the key, for the files of one lake. It is never in an error.
func (s *Store) secret(files string) string {
	where := ", URL_STYLE 'vhost'"
	if s.Endpoint != "" {
		where = ", URL_STYLE 'path', ENDPOINT " + quoted(s.Endpoint)
	}

	return fmt.Sprintf("CREATE SECRET store (TYPE s3, PROVIDER config, KEY_ID %s, SECRET %s, REGION %s, USE_SSL %t%s, SCOPE %s)",
		quoted(s.Key), quoted(s.Secret), quoted(s.Region), !s.Plain, where, quoted(files))
}

// hidden takes the keys out of a message. The store may repeat the one that it refused.
func (s *Store) hidden(message string) string {
	if s == nil {
		return message
	}

	return strings.NewReplacer(s.Secret, "", s.Key, "").Replace(message)
}
