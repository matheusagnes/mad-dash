package feature_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"database/sql"
	"encoding/pem"
	stdmaps "maps"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go.laravel.com/crypt"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/models"
	"app/rowaccess"
	"app/tests"
)

// shop is the database of a customer.
func shop(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "shop.sqlite")
	file, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if _, err := file.Exec(`CREATE TABLE orders (id INTEGER PRIMARY KEY, region TEXT, total REAL);
		INSERT INTO orders (region, total) VALUES ('south', 10), ('south', 20), ('north', 5)`); err != nil {
		t.Fatal(err)
	}

	return path
}

func connect(t *testing.T, client *laraveltest.Client, of tests.Person, change func(*models.DataSource)) models.DataSource {
	t.Helper()
	source := models.DataSource{
		OrganizationID: of.Organization.ID, Name: "Shop", Engine: "sqlite", Mode: "direct", Database: new(shop(t)),
		ReadOnly: true, Status: "unknown",
	}
	if change != nil {
		change(&source)
	}
	if err := model.Create(client.Context(), &source); err != nil {
		t.Fatal(err)
	}

	return source
}

func reload(t *testing.T, client *laraveltest.Client, source models.DataSource) models.DataSource {
	t.Helper()

	return client.Find[models.DataSource](source.ID)
}

func TestADataSourceDoesNotExistForAnotherOrganization(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	url := "/api/v1/datasources/" + connect(t, client, ana, nil).ULID

	stranger := client.WithToken(bia.Token)
	if body := stranger.Get("/api/v1/datasources").AssertOK().Body; body != `{"data":[]}` {
		t.Error(body)
	}
	const missing = "resource.not_found"
	refused(t, stranger.Get(url), http.StatusNotFound, missing)
	refused(t, stranger.PatchJSON(url, map[string]any{"name": "Mine"}), http.StatusNotFound, missing)
	refused(t, stranger.Delete(url), http.StatusNotFound, missing)
	refused(t, stranger.PostJSON(url+"/test", nil), http.StatusNotFound, missing)
	refused(t, stranger.Get(url+"/schema"), http.StatusNotFound, missing)
	refused(t, stranger.PostJSON(url+"/query", map[string]any{"sql": "SELECT 1"}), http.StatusNotFound, missing)
	refused(t, stranger.Get(url+"/access"), http.StatusNotFound, missing)
	refused(t, stranger.PutJSON(url+"/access", map[string]any{"restricted": false}), http.StatusNotFound, missing)
	client.WithToken(ana.Token).Get(url).AssertOK()
}

func TestSecretsOfADataSource(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	owner := client.WithToken(ana.Token)
	created := owner.PostJSON("/api/v1/datasources", map[string]any{
		"name": "Warehouse", "engine": "pgsql", "host": "db.customer.example", "database": "sales", "username": "reader",
		"password": "s3cret-password", "mode": "ssh", "sshHost": "jump.customer.example", "sshUser": "tunnel",
		"sshPassword": " s3cret with spaces ", "sshPrivateKey": "s3cret-key",
	}).AssertStatus(http.StatusCreated)

	source, err := model.Query[models.DataSource]().First(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	url := "/api/v1/datasources/" + source.ULID
	for _, body := range []string{created.Body, owner.Get(url).Body, owner.Get("/api/v1/datasources").Body} {
		if strings.Contains(body, "s3cret") || strings.Contains(body, *source.Password) {
			t.Error("a secret went out:", body)
		}
	}
	for want, stored := range map[string]*string{
		"s3cret-password": source.Password, " s3cret with spaces ": source.SSHPassword, "s3cret-key": source.SSHPrivateKey,
	} {
		if strings.Contains(*stored, "s3cret") {
			t.Error("stored in the clear:", *stored)
		}
		if got, err := crypt.DecryptString(client.Context(), *stored); err != nil || got != want {
			t.Errorf("stored %q, %v", got, err)
		}
	}

	// Saving the form without touching the password is not a change to review.
	before, _ := rowaccess.Fingerprint(&source)
	owner.PatchJSON(url, map[string]any{"name": "Renamed", "password": "s3cret-password"}).AssertOK()
	renamed := reload(t, client, source)
	if after, _ := rowaccess.Fingerprint(&renamed); after != before || renamed.Name != "Renamed" {
		t.Error("the settings look changed")
	}
	owner.PatchJSON(url, map[string]any{"password": "another", "sshPrivateKey": nil}).AssertOK()
	changed := reload(t, client, source)
	if after, _ := rowaccess.Fingerprint(&changed); after == before || changed.SSHPrivateKey != nil || changed.SSHPassword == nil {
		t.Error("the change was lost")
	}

	// A stored secret of another key says what to do.
	if err := model.Update(client.Context(), &changed, db.Values{"password": "eyJub3QiOiJvdXJzIn0="}); err != nil {
		t.Fatal(err)
	}
	if body := owner.PostJSON(url+"/test", nil).AssertOK().Body; !strings.Contains(body, "Type it again") {
		t.Error(body)
	}
}

func TestThePrivateKeyOfAConnectionNeverComesBack(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	owner := client.WithToken(ana.Token)
	certificate, key := pair(t)
	_, other := pair(t)
	body := func(options map[string]any, credentials any) map[string]any {
		return map[string]any{
			"name": "Shop", "engine": "pgsql", "host": "db.customer.example", "database": "sales", "username": "reader",
			"options": options, "credentials": credentials,
		}
	}
	shown := map[string]any{"ssl_mode": "verify-full", "ssl_ca": certificate, "ssl_cert": certificate}
	created := owner.PostJSON("/api/v1/datasources", body(shown, key)).AssertStatus(http.StatusCreated)
	source, err := model.Query[models.DataSource]().First(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	url := "/api/v1/datasources/" + source.ULID
	secret := strings.Split(key, "\n")[1]
	for _, answer := range []string{
		created.Body, owner.Get(url).Body, owner.Get("/api/v1/datasources").Body, *source.Credentials,
		owner.PatchJSON(url, map[string]any{"name": "Store"}).AssertOK().Body, owner.PostJSON(url+"/test", nil).AssertOK().Body,
	} {
		if strings.Contains(answer, secret) || strings.Contains(answer, "PRIVATE KEY") {
			t.Error("the private key went out:", answer)
		}
	}
	contains(t, created.Body, `"hasCredentials":true`)
	contains(t, owner.PatchJSON(url, map[string]any{"options": map[string]any{"ssl_mode": "verify-full"}}).AssertOK().Body, `"hasCredentials":false`)

	for name, wrong := range map[string]map[string]any{
		"the key of another certificate":    body(shown, other),
		"no key":                            body(shown, nil),
		"the key beside the certificate":    body(map[string]any{"ssl_cert": certificate + key}, key),
		"the key in place of the authority": body(map[string]any{"ssl_mode": "verify-ca", "ssl_ca": key}, nil),
		"a mode that does not exist":        body(map[string]any{"ssl_mode": "maybe"}, nil),
	} {
		answer := owner.PostJSON("/api/v1/datasources", wrong)
		if answer.Status != http.StatusUnprocessableEntity || !strings.Contains(answer.Body, "datasource.invalid") || strings.Contains(answer.Body, secret) {
			t.Errorf("%s: %d %s", name, answer.Status, answer.Body)
		}
	}
}

// pair is a certificate that signs itself, and its private key.
func pair(t *testing.T) (certificate, key string) {
	t.Helper()
	private, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), NotAfter: time.Now().Add(time.Hour)}
	public, err := x509.CreateCertificate(rand.Reader, template, template, &private.PublicKey, private)
	if err != nil {
		t.Fatal(err)
	}
	secret, err := x509.MarshalPKCS8PrivateKey(private)
	if err != nil {
		t.Fatal(err)
	}

	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: public})), string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: secret}))
}

func TestQueriesOnlyRead(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	owner := client.WithToken(ana.Token)
	source := connect(t, client, ana, nil)
	url := "/api/v1/datasources/" + source.ULID + "/query"

	for _, sql := range []string{
		"DELETE FROM orders", "DROP TABLE orders", "SELECT 1; DELETE FROM orders", "ATTACH 'x.sqlite' AS x",
		"WITH gone AS (DELETE FROM orders RETURNING id) SELECT * FROM gone", "PRAGMA writable_schema = 1",
		"SELECT load_extension('x')",
	} {
		refused(t, owner.PostJSON(url, map[string]any{"sql": sql}), http.StatusUnprocessableEntity, "sql.forbidden")
	}
	body := owner.PostJSON(url, map[string]any{
		"sql":    "SELECT region, SUM(total) AS total FROM orders WHERE :region IS NULL OR region = :region GROUP BY region ORDER BY region",
		"params": map[string]any{"region": "south"},
	}).AssertOK().Body
	if !strings.Contains(body, `"rows":[["south",30]],"rowCount":1`) {
		t.Error(body)
	}
	// An empty text is what an empty field of a form sends.
	body = owner.PostJSON(url, map[string]any{
		"sql": "SELECT COUNT(*) AS n FROM orders WHERE :region IS NULL OR region = :region", "params": map[string]any{"region": ""},
	}).AssertOK().Body
	if !strings.Contains(body, `"rows":[[3]]`) {
		t.Error(body)
	}

	runs, err := model.Query[models.QueryRun]().Get(client.Context())
	if err != nil || len(runs) != 2 {
		t.Fatal(len(runs), err)
	}
	if run := runs[0]; *run.UserID != ana.User.ID || run.OrganizationID != ana.Organization.ID || run.BindingsCount != 2 ||
		strings.Contains(run.SQL, "south") {
		t.Errorf("%+v", run)
	}
}

func TestOnlyAdministratorsReadTheWordsOfTheDatabase(t *testing.T) {
	const secret = "missing_column"
	question := map[string]any{"sql": "SELECT " + secret + " FROM orders"}
	for _, exposed := range []string{"true", "false"} {
		client := tests.New(t, map[string]string{"MD_EXPOSE_DRIVER_ERRORS": exposed})
		ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
		eva := tests.Join(t, client, "eva@example.com", models.Editor, &ana.Organization)
		url := "/api/v1/datasources/" + connect(t, client, ana, nil).ULID + "/query"

		owner := client.WithToken(ana.Token).PostJSON(url, question)
		refused(t, owner, http.StatusUnprocessableEntity, "query.failed")
		if strings.Contains(owner.Body, secret) != (exposed == "true") {
			t.Error(owner.Body)
		}
		editor := client.WithToken(eva.Token).PostJSON(url, question)
		if strings.Contains(editor.Body, secret) || !strings.Contains(editor.Body, `"hint":"unknown_column"`) {
			t.Error(editor.Body)
		}
	}
}

func TestAnAnswerThatIsTooLargeSaysWhatToDo(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	eva := tests.Join(t, client, "eva@example.com", models.Editor, &ana.Organization)
	url := "/api/v1/datasources/" + connect(t, client, ana, nil).ULID + "/query"
	editor := client.WithToken(eva.Token)

	answer := editor.PostJSON(url, map[string]any{"sql": "SELECT zeroblob(8000000) AS a" + strings.Repeat(", zeroblob(8000000)", 8)})
	refused(t, answer, http.StatusUnprocessableEntity, "query.failed")
	contains(t, answer.Body, `"hint":"answer_too_large"`)
	contains(t, answer.Body, "fewer columns or rows")
	editor.PostJSON(url, map[string]any{"sql": "SELECT zeroblob(8000000) AS a, id FROM orders LIMIT 1"}).AssertOK()
}

func TestWhatEachRoleDoesWithDataSources(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	eva := tests.Join(t, client, "eva@example.com", models.Editor, &ana.Organization)
	vic := tests.Join(t, client, "vic@example.com", models.Viewer, &ana.Organization)
	url := "/api/v1/datasources/" + connect(t, client, ana, nil).ULID
	question := map[string]any{"sql": "SELECT 1"}

	viewer, editor := client.WithToken(vic.Token), client.WithToken(eva.Token)
	viewer.Get(url).AssertOK()
	viewer.Get(url + "/schema").AssertOK()
	const forbidden = "auth.forbidden"
	refused(t, viewer.PostJSON(url+"/query", question), http.StatusForbidden, forbidden)
	refused(t, viewer.PostJSON(url+"/test", nil), http.StatusForbidden, forbidden)
	refused(t, viewer.PatchJSON(url, map[string]any{"name": "x"}), http.StatusForbidden, forbidden)
	refused(t, viewer.PostJSON("/api/v1/datasources", map[string]any{}), http.StatusForbidden, forbidden)
	refused(t, viewer.Get(url+"/access"), http.StatusForbidden, forbidden)
	editor.PostJSON(url+"/query", question).AssertOK()
	editor.PatchJSON(url, map[string]any{"name": "x"}).AssertOK()
	refused(t, editor.Delete(url), http.StatusForbidden, forbidden)
	refused(t, editor.Get(url+"/access"), http.StatusForbidden, forbidden)
	client.WithToken(ana.Token).Delete(url).AssertStatus(http.StatusNoContent)
	refused(t, client.WithToken(ana.Token).Get(url), http.StatusNotFound, "resource.not_found")
}

func TestAGrantOpensARestrictedDataSource(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	eva := tests.Join(t, client, "eva@example.com", models.Editor, &ana.Organization)
	other := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	url := "/api/v1/datasources/" + connect(t, client, ana, nil).ULID
	owner, editor := client.WithToken(ana.Token), client.WithToken(eva.Token)
	question := map[string]any{"sql": "SELECT 1"}
	give := func(level string) {
		t.Helper()
		owner.PutJSON(url+"/access", map[string]any{
			"restricted": true, "userIds": []string{eva.User.ULID}, "userPermissions": map[string]string{eva.User.ULID: level},
		}).AssertOK()
	}

	owner.PutJSON(url+"/access", map[string]any{"restricted": true}).AssertOK()
	refused(t, editor.Get(url), http.StatusNotFound, "resource.not_found")
	refused(t, editor.PostJSON(url+"/query", question), http.StatusNotFound, "resource.not_found")
	if body := editor.Get("/api/v1/datasources").Body; body != `{"data":[]}` {
		t.Error(body)
	}

	give("view")
	editor.PostJSON(url+"/query", question).AssertOK()
	refused(t, editor.PatchJSON(url, map[string]any{"name": "x"}), http.StatusForbidden, "auth.forbidden")
	give("edit")
	editor.PatchJSON(url, map[string]any{"name": "x"}).AssertOK()
	refused(t, editor.Get(url+"/access"), http.StatusForbidden, "auth.forbidden")
	give("manage")
	editor.Get(url + "/access").AssertOK()

	// Someone of another organization is refused, and nothing changes.
	refused(t, owner.PutJSON(url+"/access", map[string]any{"restricted": false, "userIds": []string{other.User.ULID}}),
		http.StatusUnprocessableEntity, "validation.failed")
	if body := owner.Get(url + "/access").Body; !strings.Contains(body, `"restricted":true`) || !strings.Contains(body, eva.User.ULID) {
		t.Error(body)
	}

	// Leaving out the members takes the access away, and so does the trash.
	owner.PutJSON(url+"/access", map[string]any{"restricted": true, "userIds": []string{}}).AssertOK()
	refused(t, editor.Get(url), http.StatusNotFound, "resource.not_found")
	give("manage")
	owner.Delete(url).AssertStatus(http.StatusNoContent)
	if left, err := model.Query[models.AccessGrant]().Count(client.Context()); left != 0 || err != nil {
		t.Error(left, err)
	}
}

func TestProtectedRowsCloseEveryUnreviewedDataSource(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	eva := tests.Join(t, client, "eva@example.com", models.Editor, &ana.Organization)
	protected := connect(t, client, ana, func(s *models.DataSource) { s.RowSecurityEnabled = true })
	other := connect(t, client, ana, nil)
	review := func(source models.DataSource) {
		t.Helper()
		fingerprint, err := rowaccess.Fingerprint(&source)
		if err == nil {
			err = model.Update(client.Context(), &source, db.Values{"row_security_connection_hash": fingerprint})
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	editor, owner := client.WithToken(eva.Token), client.WithToken(ana.Token)
	query := func(source models.DataSource) string {
		return editor.PostJSON("/api/v1/datasources/"+source.ULID+"/query", map[string]any{"sql": "SELECT 1"}).Body
	}

	for _, source := range []models.DataSource{protected, other} {
		if body := query(source); !strings.Contains(body, "row_scope_connection_review") {
			t.Error(body)
		}
	}
	review(protected)
	review(other)
	if body := query(protected); !strings.Contains(body, "row_scope_prepared_query_required") {
		t.Error(body)
	}
	if body := query(other); !strings.Contains(body, `"rows":[[1]]`) {
		t.Error(body)
	}

	// The number of rows would tell what the member cannot read, cached or not.
	url := "/api/v1/datasources/" + protected.ULID + "/schema"
	if body := editor.Get(url).AssertOK().Body; strings.Contains(body, `"rowCount":3`) {
		t.Error(body)
	}
	if body := owner.Get(url + "?refresh=1").AssertOK().Body; !strings.Contains(body, `"rowCount":3`) {
		t.Error(body)
	}
	if body := editor.Get(url).AssertOK().Body; strings.Contains(body, `"rowCount":3`) || !strings.Contains(body, `"cached":true`) {
		t.Error(body)
	}

	// Pointing a reviewed source to somewhere else would go around the review.
	refused(t, editor.PatchJSON("/api/v1/datasources/"+other.ULID, map[string]any{"name": "x"}), http.StatusForbidden, "auth.forbidden")
	owner.PatchJSON("/api/v1/datasources/"+other.ULID, map[string]any{"database": *protected.Database}).AssertOK()
	if body := query(other); !strings.Contains(body, "row_scope_connection_review") {
		t.Error(body)
	}
}

// A rule is about the tables of one catalog, and what a person writes can name the ones of all.
func TestAnotherCatalogOfTrinoIsNotReadAroundTheRules(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	eva := tests.Join(t, client, "eva@example.com", models.Editor, &ana.Organization)
	source := connect(t, client, ana, func(s *models.DataSource) {
		s.Engine, s.Host, s.Database, s.RowSecurityEnabled = "trino", new("trino.example.com"), new("shop"), true
	})
	fingerprint, err := rowaccess.Fingerprint(&source)
	if err != nil {
		t.Fatal(err)
	}
	if err := model.Update(client.Context(), &source, db.Values{"row_security_connection_hash": fingerprint}); err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{"SELECT * FROM other.sales.orders", "SELECT * FROM orders"} {
		body := client.WithToken(eva.Token).PostJSON("/api/v1/datasources/"+source.ULID+"/query", map[string]any{"sql": sql}).Body
		if !strings.Contains(body, "row_scope_prepared_query_required") {
			t.Errorf("%s: %s", sql, body)
		}
	}
}

func TestTheEngineIsAKnownOne(t *testing.T) {
	client := tests.New(t, nil)
	owner := client.WithToken(tests.Join(t, client, "ana@example.com", models.Owner, nil).Token)
	for engine, status := range map[string]int{"db2": http.StatusUnprocessableEntity, "Oracle": http.StatusUnprocessableEntity, "oracle": http.StatusCreated, "firebird": http.StatusCreated, "sybase": http.StatusCreated} {
		body := map[string]any{"name": engine, "engine": engine, "host": "erp.example.com", "database": "x"}
		if got := owner.PostJSON("/api/v1/datasources", body); got.Status != status {
			t.Errorf("%s: %d %s", engine, got.Status, got.Body)
		}
	}
}

func TestADataSourceCannotReachTheServerItself(t *testing.T) {
	root := t.TempDir()
	client := tests.New(t, map[string]string{"MD_BLOCK_PRIVATE_NETWORKS": "true", "MD_SQLITE_ROOT": root})
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	owner := client.WithToken(ana.Token)

	for name, body := range map[string]map[string]any{
		"this machine":      {"engine": "pgsql", "host": "127.0.0.1", "database": "x"},
		"its short name":    {"engine": "mysql", "host": "localhost", "database": "x"},
		"cloud metadata":    {"engine": "clickhouse", "host": "169.254.169.254", "database": "x"},
		"behind a tunnel":   {"engine": "pgsql", "host": "127.0.0.1", "database": "x", "mode": "ssh", "sshHost": "10.0.0.1", "sshUser": "x"},
		"a file outside":    {"engine": "sqlite", "database": shop(t)},
		"climbing out":      {"engine": "sqlite", "database": root + "/../../etc/passwd"},
		"the root itself":   {"engine": "sqlite", "database": root},
		"a file that is no": {"engine": "sqlite", "database": root + "/missing.sqlite"},
	} {
		body["name"] = name
		for _, url := range []string{"/api/v1/datasources", "/api/v1/datasources/test"} {
			if response := owner.PostJSON(url, body); response.Status != http.StatusUnprocessableEntity {
				t.Errorf("%s in %s: %d %s", name, url, response.Status, response.Body)
			}
		}
	}

	// One stored before the rule tells nothing of the ports of this machine.
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	port := int64(listener.Addr().(*net.TCPAddr).Port)
	source := connect(t, client, ana, func(s *models.DataSource) {
		s.Engine, s.Host, s.Port, s.Database = "pgsql", new("127.0.0.1"), &port, new("x")
	})
	body := owner.PostJSON("/api/v1/datasources/"+source.ULID+"/test", nil).AssertOK().Body
	if !strings.Contains(body, `"ok":false`) || strings.Contains(body, "open") || strings.Contains(body, `"step":"tcp"`) {
		t.Error(body)
	}
}

// The identity of the server opens whatever the server may, so it is not for whoever writes the
// name of a host.
func TestTheIdentityOfTheServerIsOnlyForWhatTheInstallationChose(t *testing.T) {
	client := tests.New(t, map[string]string{"MD_CLOUD_IDENTITY_HOSTS": "*.eu-west-1.rds.amazonaws.com, bigquery.googleapis.com"})
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	eva := tests.Join(t, client, "eva@example.com", models.Editor, &ana.Organization)
	const connections = "/api/v1/datasources"
	body := func(change map[string]any) map[string]any {
		body := map[string]any{
			"name": "Shop", "engine": "pgsql", "host": "shop.abc.eu-west-1.rds.amazonaws.com", "database": "shop", "username": "reader", "password": "typed",
			"options": map[string]any{"cloud_identity": "aws", "ssl_mode": "verify-full"},
		}
		stdmaps.Copy(body, change)

		return body
	}
	owner, editor := client.WithToken(ana.Token), client.WithToken(eva.Token)
	contains(t, owner.Get(connections+"/identity").AssertOK().Body, `"*.eu-west-1.rds.amazonaws.com"`)
	refused(t, editor.Get(connections+"/identity"), http.StatusForbidden, "auth.forbidden")
	refused(t, editor.PostJSON(connections, body(nil)), http.StatusForbidden, "auth.forbidden")
	made := owner.PostJSON(connections, body(nil)).AssertStatus(http.StatusCreated).Body
	contains(t, made, `"hasPassword":false`)
	url := connections + "/" + ulidOf(t, made)

	for reason, change := range map[string]map[string]any{
		"identity_closed": {"host": "eu-west-1.rds.amazonaws.com.example.com"},
		"identity_engine": {"engine": "sqlsrv", "options": map[string]any{"cloud_identity": "aws"}},
		"identity_tls":    {"options": map[string]any{"cloud_identity": "aws", "ssl_mode": "require"}},
		"identity_tunnel": {"mode": "ssh", "sshHost": "bastion.example.com", "sshUser": "x"},
	} {
		contains(t, owner.PostJSON(connections, body(change)).AssertStatus(http.StatusUnprocessableEntity).Body, `"reason":"`+reason+`"`)
	}

	// An editor may give it another name, and not another user.
	editor.PatchJSON(url, map[string]any{"name": "The shop"}).AssertOK()
	refused(t, editor.PatchJSON(url, map[string]any{"username": "admin"}), http.StatusForbidden, "auth.forbidden")
	refused(t, editor.PatchJSON(url, map[string]any{"host": "bank.abc.eu-west-1.rds.amazonaws.com"}), http.StatusForbidden, "auth.forbidden")
	owner.PatchJSON(url, map[string]any{"username": "admin"}).AssertOK()

	none := tests.New(t, nil)
	bia := tests.Join(t, none, "bia@example.com", models.Owner, nil)
	contains(t, none.WithToken(bia.Token).PostJSON(connections, body(nil)).AssertStatus(http.StatusUnprocessableEntity).Body, `"reason":"identity_closed"`)
}

func TestTheIdentityOfTheServerIsOfOneOrganization(t *testing.T) {
	const (
		connections = "/api/v1/datasources"
		hers, his   = "01JD000000000000000000HERS", "01JD0000000000000000000H1S"
	)
	client := tests.New(t, map[string]string{
		"MD_CONNECT_TIMEOUT_MS":   "1000",
		"MD_CLOUD_IDENTITY_HOSTS": "*.eu-west-1.rds.amazonaws.com, " + hers + "/*.eu-west-2.rds.amazonaws.com",
	})
	join := func(email, ulid string) *laraveltest.Client {
		person := tests.Join(t, client, email, models.Owner, nil)
		if err := model.Update(client.Context(), &person.Organization, db.Values{"ulid": ulid}); err != nil {
			t.Fatal(err)
		}

		return client.WithToken(person.Token)
	}
	body := func(region string) map[string]any {
		return map[string]any{
			"name": region, "engine": "pgsql", "host": "shop.abc." + region + ".rds.amazonaws.com", "database": "shop", "username": "reader",
			"options": map[string]any{"cloud_identity": "aws", "ssl_mode": "verify-full"},
		}
	}
	const shared, owned = "eu-west-1", "eu-west-2"

	ana := join("ana@example.com", hers)
	made := connections + "/" + ulidOf(t, ana.PostJSON(connections, body(shared)).AssertStatus(http.StatusCreated).Body)
	ana.PostJSON(connections, body(owned)).AssertStatus(http.StatusCreated)

	bia := join("bia@example.net", his)
	contains(t, bia.Get(connections+"/identity").AssertOK().Body, `"hosts":[]`)
	for _, region := range []string{shared, owned} {
		contains(t, bia.PostJSON(connections, body(region)).AssertStatus(http.StatusUnprocessableEntity).Body, `"reason":"identity_closed"`)
	}

	// What was of the only organization is of nobody now, and what it had stored does not enter either.
	contains(t, ana.Get(connections+"/identity").AssertOK().Body, `"hosts":["*.eu-west-2.rds.amazonaws.com"]`)
	change := map[string]any{"name": "Again", "username": "other"}
	contains(t, ana.PatchJSON(made, change).AssertStatus(http.StatusUnprocessableEntity).Body, `"reason":"identity_closed"`)
	contains(t, ana.PostJSON(made+"/query", map[string]any{"sql": "SELECT 1"}).AssertStatus(http.StatusUnprocessableEntity).Body, "identity_closed")
}

func TestTheConnectionTestStopsAtWhatHasToBeFixed(t *testing.T) {
	client := tests.New(t, map[string]string{"MD_CONNECT_TIMEOUT_MS": "1000"})
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	owner := client.WithToken(ana.Token)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := int64(listener.Addr().(*net.TCPAddr).Port)
	listener.Close()

	closed := connect(t, client, ana, func(s *models.DataSource) {
		s.Engine, s.Host, s.Port, s.Database = "pgsql", new("127.0.0.1"), &port, new("x")
	})
	body := owner.PostJSON("/api/v1/datasources/"+closed.ULID+"/test", nil).AssertOK().Body
	if !strings.Contains(body, `"step":"tcp","ok":false`) || !strings.Contains(body, `"reason":"connection_refused"`) ||
		strings.Contains(body, `"step":"connect"`) || reload(t, client, closed).Status != "offline" {
		t.Error(body)
	}

	working := connect(t, client, ana, nil)
	body = owner.PostJSON("/api/v1/datasources/"+working.ULID+"/test", nil).AssertOK().Body
	if stored := reload(t, client, working); !strings.Contains(body, `"ok":true`) || stored.Status != "online" || stored.ServerVersion == nil {
		t.Error(body)
	}
}

func TestAConnectionIsTriedBeforeItIsStored(t *testing.T) {
	const try = "/api/v1/datasources/test"
	client := tests.New(t, map[string]string{"MD_CONNECT_TIMEOUT_MS": "1000"})
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	eva := tests.Join(t, client, "eva@example.com", models.Editor, &ana.Organization)
	vic := tests.Join(t, client, "vic@example.com", models.Viewer, &ana.Organization)
	owner := client.WithToken(ana.Token)
	file := map[string]any{"name": "Shop", "engine": "sqlite", "database": shop(t)}

	body := client.WithToken(eva.Token).PostJSON(try, file).AssertOK().Body
	contains(t, body, `"ok":true`)
	contains(t, body, `"step":"query"`)
	refused(t, client.WithToken(vic.Token).PostJSON(try, file), http.StatusForbidden, "auth.forbidden")
	refused(t, owner.PostJSON(try, map[string]any{"name": "Shop"}), http.StatusUnprocessableEntity, "validation.failed")

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	go func() {
		for {
			connection, err := listener.Accept()
			if err != nil {
				return
			}
			connection.Close()
		}
	}()
	const secret = "p@ss word/7"
	body = owner.PostJSON(try, map[string]any{
		"name": "Store", "engine": "pgsql", "host": "127.0.0.1", "port": listener.Addr().(*net.TCPAddr).Port, "database": "x", "username": "u", "password": secret,
	}).AssertOK().Body
	contains(t, body, `"step":"tcp","ok":true`)
	contains(t, body, `"ok":false`)
	if strings.Contains(body, secret) || strings.Contains(body, url.QueryEscape(secret)) {
		t.Error("the password came back: ", body)
	}

	// Nothing of it is there, neither the source nor what was asked.
	if stored := owner.Get("/api/v1/datasources").AssertOK().Body; stored != `{"data":[]}` {
		t.Error(stored)
	}
	for _, table := range []string{"data_sources", "query_runs"} {
		if rows, err := db.Table(table).Count(client.Context()); err != nil || rows != 0 {
			t.Errorf("%s has %d rows: %v", table, rows, err)
		}
	}
}

// Each person may try only so many hosts and passwords, stored or not.
func TestTryingConnectionsHasALimit(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	owner := client.WithToken(ana.Token)
	stored := "/api/v1/datasources/" + connect(t, client, ana, nil).ULID + "/test"
	for range 10 {
		owner.PostJSON(stored, nil).AssertOK()
	}
	owner.PostJSON("/api/v1/datasources/test", map[string]any{"name": "Shop", "engine": "sqlite", "database": shop(t)}).AssertStatus(http.StatusTooManyRequests)
}

func TestAStoredPasswordDoesNotGoToAnotherServer(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	seal := func(secret string) *string {
		sealed, err := crypt.EncryptString(client.Context(), secret)
		if err != nil {
			t.Fatal(err)
		}

		return &sealed
	}
	fresh := func(change func(*models.DataSource)) models.DataSource {
		return connect(t, client, ana, func(source *models.DataSource) {
			source.Engine, source.Host, source.Database, source.Username = "pgsql", new("8.8.8.8"), new("sales"), new("reader")
			source.Password = seal("s3cret")
			if change != nil {
				change(source)
			}
		})
	}
	tunneled := func(source *models.DataSource) {
		source.Mode, source.SSHHost, source.SSHUser = "ssh", new("8.8.4.4"), new("tunnel")
		source.SSHPassword = seal("s3cret-tunnel")
	}
	checked := func(source *models.DataSource) { source.Options = new(`{"ssl_mode":"verify-ca"}`) }
	authority, _ := pair(t)
	owner := client.WithToken(ana.Token)
	for name, attempt := range map[string]struct {
		source func(*models.DataSource)
		change map[string]any
		wants  []string
	}{
		"another server":        {nil, map[string]any{"host": "1.1.1.1"}, []string{"password"}},
		"another port":          {nil, map[string]any{"port": 6543}, []string{"password"}},
		"another engine":        {nil, map[string]any{"engine": "mysql"}, []string{"password"}},
		"a tunnel in between":   {nil, map[string]any{"mode": "ssh", "sshHost": "1.1.1.1", "sshUser": "x"}, []string{"password"}},
		"another tunnel":        {tunneled, map[string]any{"sshHost": "1.1.1.1"}, []string{"password", "sshPassword"}},
		"a password of null":    {nil, map[string]any{"host": "1.1.1.1", "password": nil}, nil},
		"typed again":           {nil, map[string]any{"host": "1.1.1.1", "password": "s3cret"}, nil},
		"the port it had":       {nil, map[string]any{"port": 5432}, nil},
		"only the name":         {tunneled, map[string]any{"name": "Shop 2", "host": "8.8.8.8", "sshHost": "8.8.4.4", "sshPort": 22}, nil},
		"one without secrets":   {func(source *models.DataSource) { source.Password = nil }, map[string]any{"host": "1.1.1.1"}, nil},
		"encryption turned off": {func(source *models.DataSource) { source.Engine = "sqlsrv" }, map[string]any{"options": map[string]any{"encrypt": false}}, []string{"password"}},
		"a weaker mode":         {checked, map[string]any{"options": map[string]any{"ssl_mode": "require"}}, []string{"password"}},
		"another authority":     {checked, map[string]any{"options": map[string]any{"ssl_mode": "verify-ca", "ssl_ca": authority}}, []string{"password"}},
		"a stronger mode":       {nil, map[string]any{"options": map[string]any{"ssl_mode": "verify-full"}}, nil},
	} {
		source := fresh(attempt.source)
		answer := owner.PatchJSON("/api/v1/datasources/"+source.ULID, attempt.change)
		if attempt.wants == nil {
			if answer.Status != http.StatusOK {
				t.Errorf("%s: %d %s", name, answer.Status, answer.Body)
			}
			continue
		}
		refused(t, answer, http.StatusUnprocessableEntity, "validation.failed")
		for _, field := range attempt.wants {
			contains(t, answer.Body, `"`+field+`":["required"]`)
		}
		if now := reload(t, client, source); *now.Host != "8.8.8.8" || now.Engine != source.Engine {
			t.Errorf("%s: it changed anyway", name)
		}
	}

	// A file takes no password, and the one of the server must not wait there for another.
	source := fresh(nil)
	owner.PatchJSON("/api/v1/datasources/"+source.ULID, map[string]any{"engine": "sqlite", "host": nil, "database": shop(t)}).AssertOK()
	if reload(t, client, source).Password != nil {
		t.Error("the password of the server is still there")
	}
}
