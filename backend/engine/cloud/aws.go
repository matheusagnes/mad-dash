package cloud

import (
	"cmp"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"encoding/xml"
	"errors"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
)

// keys sign for a machine in AWS.
type keys struct {
	ID      string    `json:"AccessKeyId"`
	Secret  string    `json:"SecretAccessKey"`
	Session string    `json:"Token"`
	Until   time.Time `json:"Expiration"`
}

// signedLasts is the longest that a database of AWS takes.
const signedLasts = 15 * time.Minute

// signed is the password of a database of AWS: an address that only the holder of the keys could
// have signed. It is good for one host and one user.
func (i *Identity) signed(ctx context.Context, database Database) (string, time.Duration, error) {
	host := strings.ToLower(database.Host)
	region := i.region(host)
	if region == "" {
		return "", 0, errors.New("the name of the server does not say its region, and AWS_REGION is empty")
	}
	keys, err := i.keysOfAWS(ctx, region)
	if err != nil {
		return "", 0, err
	}
	port := cmp.Or(database.Port, map[string]int{"pgsql": 5432, "mysql": 3306}[database.Engine])
	query := url.Values{"Action": {"connect"}, "DBUser": {database.User}}
	address := presign(keys, request{
		host: net.JoinHostPort(host, strconv.Itoa(port)), path: "/", query: query,
		service: "rds-db", region: region, payload: hex.EncodeToString(sha256.New().Sum(nil)),
	}, i.now(), signedLasts)

	return address, signedLasts - time.Minute, nil
}

// region reads it in the name of the server: name.id.REGION.rds.amazonaws.com.
func (i *Identity) region(host string) string {
	labels := strings.Split(host, ".")
	if at := slices.Index(labels, "rds"); at > 0 && strings.HasPrefix(strings.Join(labels[at:], "."), "rds.amazonaws.com") {
		return labels[at-1]
	}

	return i.or("AWS_REGION", i.env("AWS_DEFAULT_REGION"))
}

type request struct {
	host, path, service, region string
	query                       url.Values
	payload                     string // its SHA-256, or what goes in its place
}

// presign is the version 4 of the signatures of AWS, in the query.
func presign(keys keys, r request, now time.Time, lasts time.Duration) string {
	moment := now.UTC().Format("20060102T150405Z")
	scope := strings.Join([]string{moment[:8], r.region, r.service, "aws4_request"}, "/")
	query := url.Values{}
	for name, values := range r.query {
		query[name] = values
	}
	query.Set("X-Amz-Algorithm", "AWS4-HMAC-SHA256")
	query.Set("X-Amz-Credential", keys.ID+"/"+scope)
	query.Set("X-Amz-Date", moment)
	query.Set("X-Amz-Expires", strconv.Itoa(int(lasts.Seconds())))
	query.Set("X-Amz-SignedHeaders", "host")
	if keys.Session != "" {
		query.Set("X-Amz-Security-Token", keys.Session)
	}
	written := strings.ReplaceAll(query.Encode(), "+", "%20")
	canonical := sha256.Sum256([]byte(strings.Join([]string{http.MethodGet, r.path, written, "host:" + r.host, "", "host", r.payload}, "\n")))
	text := strings.Join([]string{"AWS4-HMAC-SHA256", moment, scope, hex.EncodeToString(canonical[:])}, "\n")
	signature := hmacOf(signingKey(keys.Secret, moment[:8], r.region, r.service), text)

	return r.host + r.path + "?" + written + "&X-Amz-Signature=" + hex.EncodeToString(signature)
}

func signingKey(secret, day, region, service string) []byte {
	key := []byte("AWS4" + secret)
	for _, part := range []string{day, region, service, "aws4_request"} {
		key = hmacOf(key, part)
	}

	return key
}

func hmacOf(key []byte, text string) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(text))

	return mac.Sum(nil)
}

// keysOfAWS looks where the tools of AWS do, in the same order.
func (i *Identity) keysOfAWS(ctx context.Context, region string) (keys, error) {
	if id, secret := i.env("AWS_ACCESS_KEY_ID"), i.env("AWS_SECRET_ACCESS_KEY"); id != "" && secret != "" {
		return keys{ID: id, Secret: secret, Session: i.env("AWS_SESSION_TOKEN")}, nil
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.keys.ID != "" && i.now().Add(margin).Before(i.keys.Until) {
		return i.keys, nil
	}
	find := i.keysOfMachine
	switch {
	case i.env("AWS_WEB_IDENTITY_TOKEN_FILE") != "" && i.env("AWS_ROLE_ARN") != "":
		find = func(ctx context.Context) (keys, error) { return i.keysOfRole(ctx, region) }
	case i.env("AWS_CONTAINER_CREDENTIALS_RELATIVE_URI")+i.env("AWS_CONTAINER_CREDENTIALS_FULL_URI") != "":
		find = i.keysOfContainer
	}
	found, err := find(ctx)
	if err != nil {
		return keys{}, err
	}
	if found.ID == "" || found.Secret == "" {
		return keys{}, errors.New("this machine has no role in AWS")
	}
	i.keys = found

	return found, nil
}

// keysOfRole is for a pod of Kubernetes: its account becomes a role.
func (i *Identity) keysOfRole(ctx context.Context, region string) (keys, error) {
	token, err := os.ReadFile(i.env("AWS_WEB_IDENTITY_TOKEN_FILE"))
	if err != nil {
		return keys{}, errors.New("the file of AWS_WEB_IDENTITY_TOKEN_FILE cannot be read")
	}
	domain := "amazonaws.com"
	if strings.HasPrefix(region, "cn-") {
		domain += ".cn"
	}
	answer, err := i.ask(ctx, http.MethodPost, i.or("AWS_ENDPOINT_URL_STS", "https://sts."+region+"."+domain)+"/", nil, url.Values{
		"Action": {"AssumeRoleWithWebIdentity"}, "Version": {"2011-06-15"}, "RoleArn": {i.env("AWS_ROLE_ARN")},
		"RoleSessionName": {i.or("AWS_ROLE_SESSION_NAME", "mad-dash")}, "WebIdentityToken": {strings.TrimSpace(string(token))},
	})
	if err != nil {
		return keys{}, err
	}
	var found struct {
		Keys struct {
			ID      string    `xml:"AccessKeyId"`
			Secret  string    `xml:"SecretAccessKey"`
			Session string    `xml:"SessionToken"`
			Until   time.Time `xml:"Expiration"`
		} `xml:"AssumeRoleWithWebIdentityResult>Credentials"`
	}
	if err := xml.Unmarshal(answer, &found); err != nil {
		return keys{}, errors.New("the answer of AWS about the role cannot be read")
	}

	return keys(found.Keys), nil
}

// keysOfContainer is for ECS, and for the pods of EKS with an agent.
func (i *Identity) keysOfContainer(ctx context.Context) (keys, error) {
	address := i.env("AWS_CONTAINER_CREDENTIALS_FULL_URI")
	if relative := i.env("AWS_CONTAINER_CREDENTIALS_RELATIVE_URI"); relative != "" {
		address = "http://169.254.170.2" + relative
	}
	headers := map[string]string{}
	if file := i.env("AWS_CONTAINER_AUTHORIZATION_TOKEN_FILE"); file != "" {
		token, err := os.ReadFile(file)
		if err != nil {
			return keys{}, errors.New("the file of AWS_CONTAINER_AUTHORIZATION_TOKEN_FILE cannot be read")
		}
		headers["Authorization"] = strings.TrimSpace(string(token))
	} else if token := i.env("AWS_CONTAINER_AUTHORIZATION_TOKEN"); token != "" {
		headers["Authorization"] = token
	}

	return readKeys(i.ask(ctx, http.MethodGet, address, headers, nil))
}

// keysOfMachine is for EC2.
func (i *Identity) keysOfMachine(ctx context.Context) (keys, error) {
	root := strings.TrimSuffix(i.or("AWS_EC2_METADATA_SERVICE_ENDPOINT", "http://169.254.169.254"), "/") + "/latest/"
	session, err := i.ask(ctx, http.MethodPut, root+"api/token", map[string]string{"X-aws-ec2-metadata-token-ttl-seconds": "300"}, nil)
	if err != nil {
		return keys{}, err
	}
	headers := map[string]string{"X-aws-ec2-metadata-token": string(session)}
	role, err := i.ask(ctx, http.MethodGet, root+"meta-data/iam/security-credentials/", headers, nil)
	if err != nil {
		return keys{}, err
	}
	name, _, _ := strings.Cut(strings.TrimSpace(string(role)), "\n")

	return readKeys(i.ask(ctx, http.MethodGet, root+"meta-data/iam/security-credentials/"+url.PathEscape(name), headers, nil))
}

func readKeys(answer []byte, err error) (keys, error) {
	if err != nil {
		return keys{}, err
	}
	var found keys
	if err := json.Unmarshal(answer, &found); err != nil {
		return keys{}, errors.New("the answer of AWS about this machine cannot be read")
	}

	return found, nil
}
