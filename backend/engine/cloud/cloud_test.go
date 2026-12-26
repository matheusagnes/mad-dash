package cloud

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/hex"
	"encoding/json/v2"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var noon = time.Date(2026, 5, 4, 12, 0, 0, 0, time.UTC)

// machine is one in a cloud, whose services all answer at the same address.
func machine(t *testing.T, env map[string]string, answer func(r *http.Request, form url.Values) string) (*Identity, *int) {
	t.Helper()
	asked := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked++
		text, _ := io.ReadAll(r.Body)
		form, _ := url.ParseQuery(string(text))
		body := answer(r, form)
		if body == "" {
			http.Error(w, "the secret of somebody", http.StatusForbidden)

			return
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, body)
	}))
	t.Cleanup(server.Close)
	i := New(func(name string) string { return strings.ReplaceAll(env[name], "SERVER", server.URL) })
	i.now = func() time.Time { return noon }

	return i, &asked
}

func file(t *testing.T, text string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}

	return path
}

// The examples of the documentation of AWS.
func TestTheSignatureIsTheOneOfAWS(t *testing.T) {
	if key := hex.EncodeToString(signingKey("wJalrXUtnFEMI/K7MDENG+bPxRfiCYEXAMPLEKEY", "20120215", "us-east-1", "iam")); key != "f4780e2d9f65fa895f9c67b32ce1baf0b0d8a43505a000a1a9e090d414db404d" {
		t.Errorf("the key is %s", key)
	}
	address := presign(keys{ID: "AKIAIOSFODNN7EXAMPLE", Secret: "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY"}, request{
		host: "examplebucket.s3.amazonaws.com", path: "/test.txt", service: "s3", region: "us-east-1", payload: "UNSIGNED-PAYLOAD",
	}, time.Date(2013, 5, 24, 0, 0, 0, 0, time.UTC), 24*time.Hour)
	if !strings.HasSuffix(address, "&X-Amz-Signature=aeeed9bbccd4d02ee5c0109b86d86835f995330da4c265957d157751f604d404") {
		t.Errorf("got %s", address)
	}
}

const ofRole = `<AssumeRoleWithWebIdentityResponse xmlns="https://sts.amazonaws.com/doc/2011-06-15/"><AssumeRoleWithWebIdentityResult>
	<Credentials><AccessKeyId>ROLE</AccessKeyId><SecretAccessKey>s</SecretAccessKey><SessionToken>of a role</SessionToken><Expiration>2026-05-04T13:00:00Z</Expiration></Credentials>
	</AssumeRoleWithWebIdentityResult></AssumeRoleWithWebIdentityResponse>`

func TestEveryWayToBeAMachineOfAWS(t *testing.T) {
	database := Database{Engine: "pgsql", Host: "Shop.abc.eu-west-1.rds.amazonaws.com", User: "reader"}
	ofMachine := `{"Code": "Success", "AccessKeyId": "%s", "SecretAccessKey": "s", "Token": "t", "Expiration": "2026-05-04T13:00:00Z"}`
	for name, test := range map[string]struct {
		env    map[string]string
		answer func(r *http.Request, form url.Values) string
		id     string
		asked  int
	}{
		"keys of the environment": {map[string]string{"AWS_ACCESS_KEY_ID": "ENV", "AWS_SECRET_ACCESS_KEY": "s"}, nil, "ENV", 0},
		"a pod": {
			map[string]string{"AWS_WEB_IDENTITY_TOKEN_FILE": file(t, "of the pod\n"), "AWS_ROLE_ARN": "arn:role", "AWS_ENDPOINT_URL_STS": "SERVER"},
			func(r *http.Request, form url.Values) string {
				if form.Get("WebIdentityToken") != "of the pod" || form.Get("RoleArn") != "arn:role" {
					return ""
				}

				return ofRole
			}, "ROLE", 1,
		},
		"a container": {
			map[string]string{"AWS_CONTAINER_CREDENTIALS_FULL_URI": "SERVER/keys", "AWS_CONTAINER_AUTHORIZATION_TOKEN": "let me in"},
			func(r *http.Request, _ url.Values) string {
				if r.URL.Path != "/keys" || r.Header.Get("Authorization") != "let me in" {
					return ""
				}

				return fmt.Sprintf(ofMachine, "TASK")
			}, "TASK", 1,
		},
		"a machine": {
			map[string]string{"AWS_EC2_METADATA_SERVICE_ENDPOINT": "SERVER"},
			func(r *http.Request, _ url.Values) string {
				switch {
				case r.Method == http.MethodPut && r.URL.Path == "/latest/api/token":
					return "session"
				case r.Header.Get("X-aws-ec2-metadata-token") != "session":
					return ""
				case r.URL.Path == "/latest/meta-data/iam/security-credentials/":
					return "web"
				case r.URL.Path == "/latest/meta-data/iam/security-credentials/web":
					return fmt.Sprintf(ofMachine, "EC2")
				}

				return ""
			}, "EC2", 3,
		},
	} {
		i, asked := machine(t, test.env, test.answer)
		for range 2 { // the keys are asked for once
			token, lasts, err := i.Token(t.Context(), AWS, database)
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			address, err := url.Parse("https://" + token)
			if err != nil {
				t.Fatal(err)
			}
			query := address.Query()
			if address.Host != "shop.abc.eu-west-1.rds.amazonaws.com:5432" || query.Get("Action") != "connect" || query.Get("DBUser") != "reader" ||
				query.Get("X-Amz-Credential") != test.id+"/20260504/eu-west-1/rds-db/aws4_request" || lasts <= 0 {
				t.Errorf("%s: got %s", name, token)
			}
		}
		if *asked != test.asked {
			t.Errorf("%s: asked %d times", name, *asked)
		}
	}
}

func TestTheIdentityOfGoogle(t *testing.T) {
	i, asked := machine(t, map[string]string{"GCE_METADATA_HOST": "SERVER"}, func(r *http.Request, _ url.Values) string {
		if r.Header.Get("Metadata-Flavor") != "Google" {
			return ""
		}

		return `{"access_token": "for ` + r.URL.Query().Get("scopes") + `", "expires_in": 3600, "token_type": "Bearer"}`
	})
	env := i.env
	i.env = func(name string) string { return strings.TrimPrefix(env(name), "http://") }
	for engine, scope := range map[string]string{"pgsql": "sqlservice.login", "mysql": "sqlservice.login", "bigquery": "bigquery"} {
		token, _, err := i.Token(t.Context(), Google, Database{Engine: engine})
		if err != nil || token != "for https://www.googleapis.com/auth/"+scope {
			t.Errorf("%s: %q %v", engine, token, err)
		}
	}
	if *asked != 2 {
		t.Errorf("asked %d times, for two scopes", *asked)
	}
	i.now = func() time.Time { return noon.Add(59 * time.Minute) }
	if _, _, err := i.Token(t.Context(), Google, Database{Engine: "bigquery"}); err != nil || *asked != 3 {
		t.Errorf("a token about to end is given again: %v", err)
	}
}

func TestTheKeyFileOfGoogle(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.FormValue("assertion") == "" {
			http.Error(w, "", http.StatusBadRequest)

			return
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"access_token": "of the file", "expires_in": 3600}`)
	}))
	defer server.Close()
	text, err := json.Marshal(map[string]string{
		"type": "service_account", "client_email": "a@b.iam.gserviceaccount.com", "token_uri": server.URL,
		"private_key": string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})),
	})
	if err != nil {
		t.Fatal(err)
	}
	path := file(t, string(text))
	i := New(func(name string) string { return map[string]string{"GOOGLE_APPLICATION_CREDENTIALS": path}[name] })
	if token, lasts, err := i.Token(t.Context(), Google, Database{Engine: "pgsql"}); err != nil || token != "of the file" || lasts <= 0 {
		t.Errorf("got %q for %s: %v", token, lasts, err)
	}
}

func TestEveryWayToBeAMachineOfAzure(t *testing.T) {
	for name, test := range map[string]struct {
		env    map[string]string
		answer func(r *http.Request, form url.Values) string
	}{
		"a machine": {
			map[string]string{"AZURE_POD_IDENTITY_AUTHORITY_HOST": "SERVER", "AZURE_CLIENT_ID": "one"},
			func(r *http.Request, _ url.Values) string {
				if r.Header.Get("Metadata") != "true" || r.URL.Query().Get("client_id") != "one" {
					return ""
				}

				return `{"access_token": "` + r.URL.Query().Get("resource") + `", "expires_in": "3600"}`
			},
		},
		"an app": {
			map[string]string{"IDENTITY_ENDPOINT": "SERVER/msi", "IDENTITY_HEADER": "secret"},
			func(r *http.Request, _ url.Values) string {
				if r.Header.Get("X-IDENTITY-HEADER") != "secret" {
					return ""
				}

				return `{"access_token": "` + r.URL.Query().Get("resource") + `", "expires_on": "` + fmt.Sprint(noon.Add(time.Hour).Unix()) + `"}`
			},
		},
		"a pod": {
			map[string]string{"AZURE_FEDERATED_TOKEN_FILE": file(t, "of the pod"), "AZURE_TENANT_ID": "tenant", "AZURE_CLIENT_ID": "one", "AZURE_AUTHORITY_HOST": "SERVER/"},
			func(r *http.Request, form url.Values) string {
				if r.URL.Path != "/tenant/oauth2/v2.0/token" || form.Get("client_assertion") != "of the pod" {
					return ""
				}

				return `{"access_token": "` + strings.TrimSuffix(form.Get("scope"), "/.default") + `", "expires_in": 3600}`
			},
		},
	} {
		i, _ := machine(t, test.env, test.answer)
		for engine, resource := range map[string]string{"pgsql": "https://ossrdbms-aad.database.windows.net", "sqlsrv": "https://database.windows.net"} {
			if token, _, err := i.Token(t.Context(), Azure, Database{Engine: engine}); err != nil || token != resource {
				t.Errorf("%s, %s: %q %v", name, engine, token, err)
			}
		}
	}
}

func TestWhatHasNoIdentity(t *testing.T) {
	i, _ := machine(t, map[string]string{"GCE_METADATA_HOST": "127.0.0.1:1"}, func(*http.Request, url.Values) string { return "" })
	for _, one := range []struct {
		cloud    string
		database Database
	}{
		{"", Database{Engine: "pgsql"}},
		{AWS, Database{Engine: "sqlsrv"}},
		{Google, Database{Engine: "clickhouse"}},
		{Google, Database{Engine: "pgsql"}},
		{AWS, Database{Engine: "pgsql", Host: "db.example.com"}}, // of no region
	} {
		if token, _, err := i.Token(context.Background(), one.cloud, one.database); err == nil || token != "" {
			t.Errorf("%+v got %q", one, token)
		}
	}
	refused, _ := machine(t, map[string]string{"AZURE_POD_IDENTITY_AUTHORITY_HOST": "SERVER"}, func(*http.Request, url.Values) string { return "" })
	if _, _, err := refused.Token(t.Context(), Azure, Database{Engine: "pgsql"}); err == nil || strings.Contains(err.Error(), "secret") {
		t.Errorf("got %v", err)
	}
}
