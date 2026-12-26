package engine

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// ofTests is where every test of this package leaves the files, and nothing for the disk. The same
// tests run twice: a store has to do all that a disk does.
var ofTests = func() *Store {
	store, err := ReadStore(os.Getenv)
	if err != nil {
		panic(err)
	}

	return store
}()

// aroundIt is all that the engine gets from its environment.
func aroundIt() []string {
	around := []string{}
	for _, name := range StoreVariables {
		if value := os.Getenv(name); value != "" {
			around = append(around, name+"="+value)
		}
	}

	return around
}

func needsStore(t *testing.T) {
	t.Helper()
	if ofTests == nil {
		t.Skip("MD_LAKE_S3_BUCKET is a store to try")
	}
}

// theStore is DuckDB with the key of the bucket, and without any catalog.
func theStore(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("duckdb", "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	db.SetMaxOpenConns(1)
	for _, statement := range append(append([]string{"SET extension_directory = " + quoted(os.Getenv("MD_LAKE_EXTENSIONS"))}, ofTests.settings()...), ofTests.secret("everything", remote+ofTests.Bucket+"/")) {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}

	return db
}

// inStore are the files of a lake in the store, and their size.
func inStore(t *testing.T, lake Lake) map[string]int64 {
	t.Helper()
	files := map[string]int64{}
	if ofTests == nil {
		return files
	}
	db, all := theStore(t), quoted(ofTests.files(filepath.Base(lake.Folder))+"**")
	var many int
	if err := db.QueryRow("SELECT count(*) FROM glob(" + all + ")").Scan(&many); err != nil {
		t.Fatal(err)
	}
	if many == 0 {
		return files
	}
	rows, err := db.Query("SELECT filename, size FROM read_blob(" + all + ")")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		var size int64
		if err := rows.Scan(&name, &size); err != nil {
			t.Fatal(err)
		}
		files[name] = size
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}

	return files
}

// published is what the tables of a lake take, wherever they are.
func published(t *testing.T, lake Lake) (bytes int64, files int) {
	t.Helper()
	bytes, files = size(t, lake.Published())
	for _, size := range inStore(t, lake) {
		bytes, files = bytes+size, files+1
	}

	return bytes, files
}

// remainsInStore are the files that have a text, for whoever has the catalog, and the ones that no
// key of the catalog opens.
func remainsInStore(t *testing.T, lake Lake, text string) []string {
	t.Helper()
	there := inStore(t, lake)
	if len(there) == 0 {
		return nil
	}
	catalog, err := plainly(filepath.Join(lake.Published(), catalogFile))
	if err != nil {
		t.Fatal(err)
	}
	defer catalog.Close()
	keys := map[string]string{}
	rows, err := catalog.Query("SELECT path, encryption_key FROM ducklake_data_file UNION ALL SELECT path, encryption_key FROM ducklake_delete_file")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var path, key string
		if err := rows.Scan(&path, &key); err != nil {
			t.Fatal(err)
		}
		keys[filepath.Base(path)] = key
	}
	db := theStore(t)
	var found []string
	for file := range there {
		key, ok := keys[filepath.Base(file)]
		if !ok {
			found = append(found, "a file of nobody")

			continue
		}
		var rows int
		// What erasing writes again is as closed as the rest.
		if err := db.QueryRow("SELECT count(*) FROM read_parquet(" + quoted(file) + ")").Scan(&rows); err == nil {
			t.Errorf("whoever has the bucket reads %s", file)
		}
		if err := db.QueryRow("SELECT count(*) FROM read_parquet("+quoted(file)+", encryption_config = {footer_key_value: from_base64("+quoted(key)+")}) AS r WHERE contains(lower(r::VARCHAR), lower($1))", text).Scan(&rows); err != nil {
			t.Fatal(err)
		}
		if rows > 0 {
			found = append(found, file)
		}
	}

	return found
}

func TestAStoreIsReadFromTheVariables(t *testing.T) {
	whole := map[string]string{
		"MD_LAKE_S3_BUCKET": "lakes", "MD_LAKE_S3_PREFIX": "/mad/dash/", "MD_LAKE_S3_ENDPOINT": "https://storage.example.com:9000/",
		"MD_LAKE_S3_KEY_ID": "id", "MD_LAKE_S3_SECRET": "the-secret",
	}
	read := func(name, value string) (*Store, error) {
		changed := maps.Clone(whole)
		changed[name] = value

		return ReadStore(func(name string) string { return changed[name] })
	}
	if store, err := read("MD_LAKE_S3_BUCKET", ""); store != nil || err != nil {
		t.Errorf("without a bucket it is %v, %v", store, err)
	}
	store, err := read("MD_LAKE_S3_REGION", "")
	if err != nil {
		t.Fatal(err)
	}
	if got := store.files("one"); got != "s3://lakes/mad/dash/one/" {
		t.Errorf("the files are in %s", got)
	}
	if secret := store.secret("files", "s3://lakes/one/"); !strings.Contains(secret, "'path'") || !strings.Contains(secret, "'storage.example.com:9000'") || !strings.Contains(secret, "USE_SSL true") {
		t.Error("the secret does not have the address")
	}
	if got := store.hidden("id of the-secret"); got != " of " {
		t.Errorf("it says %q", got)
	}
	for name, values := range map[string][]string{
		"MD_LAKE_S3_BUCKET":   {"a", "Lakes", "lakes/x", "lakes*", "lakes'"},
		"MD_LAKE_S3_PREFIX":   {"..", "a//b", "a*", "a'b", "a b"},
		"MD_LAKE_S3_ENDPOINT": {"storage.example.com", "ftp://x", "https://", "https://id:the-secret@x", "https://x/lakes", "https://x?y=1", "https://x', y"},
		"MD_LAKE_S3_REGION":   {"a b", "x'"},
		"MD_LAKE_S3_KEY_ID":   {""},
		"MD_LAKE_S3_SECRET":   {""},
		"MD_LAKE_S3_CA":       {"/there/is/none"},
	} {
		for _, value := range values {
			if store, err := read(name, value); err == nil {
				t.Errorf("%s=%q gave %+v", name, value, store)
			} else if strings.Contains(err.Error(), "the-secret") {
				t.Errorf("%s=%q told the key", name, value)
			}
		}
	}
	delete(whole, "MD_LAKE_S3_ENDPOINT")
	if _, err := read("MD_LAKE_S3_REGION", ""); err == nil {
		t.Error("Amazon needs a region")
	}
}

func TestALakeIsOnlyMovedToAPlaceThatThereIs(t *testing.T) {
	lake := registry(t)
	onDisk := writing()
	onDisk.Store = nil
	if ofTests == nil {
		if failure := Carry(t.Context(), lake, onDisk, Order{Move: InStore}).Failure; failure == nil || failure.Code != "refused" {
			t.Errorf("without a store it gave %+v", failure)
		}
		if outcome := Carry(t.Context(), lake, onDisk, Order{Move: Disk}); outcome.Failure != nil || !strings.Contains(string(outcome.Answer), `"moved":false`) {
			t.Errorf("to where it is it gave %+v", outcome)
		}
		if _, err := os.Stat(filepath.Join(lake.Folder, storedFile)); err == nil {
			t.Error("nothing is in a store, and there is a count of it")
		}
	} else if outcome := Carry(t.Context(), lake, onDisk, Order{Tidy: &Tidying{}}); outcome.Failure == nil || !strings.Contains(outcome.Failure.Message, "MD_LAKE_S3_BUCKET") {
		t.Errorf("a lake in a store that nobody told of gave %+v", outcome)
	}
	if failure := Carry(t.Context(), lake, writing(), Order{Move: "elsewhere"}).Failure; failure == nil || failure.Code != "refused" {
		t.Errorf("to nowhere it gave %+v", failure)
	}
}

func TestTheStoreOnlyHasWhatNobodyCanRead(t *testing.T) {
	needsStore(t)
	lake := registry(t)
	files := inStore(t, lake)
	if len(files) < 3 {
		t.Fatalf("the files are not in the store: %v", files)
	}
	db := theStore(t)
	for file := range files {
		var rows int
		if err := db.QueryRow("SELECT count(*) FROM read_parquet(" + quoted(file) + ")").Scan(&rows); err == nil {
			t.Errorf("whoever has the bucket reads %s", file)
		}
	}
	if _, files := size(t, filepath.Join(lake.Published(), "files")); files > 0 {
		t.Errorf("%d files are on the disk", files)
	}

	var bytes int64
	for _, size := range files {
		bytes += size
	}
	// A file that no version has any more is still there until it is tidied.
	if outcome := Carry(t.Context(), lake, writing(), Order{Tidy: &Tidying{}}); outcome.Failure != nil {
		t.Fatalf("%+v", outcome.Failure)
	}
	text, err := os.ReadFile(filepath.Join(lake.Folder, storedFile))
	noted, _ := strconv.ParseInt(string(text), 10, 64)
	if err != nil || noted <= 0 || noted > bytes {
		t.Errorf("of %d bytes it noted %q (%v)", bytes, text, err)
	}

	if outcome := Carry(t.Context(), lake, writing(), Order{Empty: true}); outcome.Failure != nil {
		t.Fatalf("%+v", outcome.Failure)
	}
	if left := inStore(t, lake); len(left) > 0 {
		t.Errorf("they are still there: %v", left)
	}
}

// Without the guard too.
func TestAReaderOnlyOpensItsPartOfTheStore(t *testing.T) {
	needsStore(t)
	mine, other := registry(t), registry(t)
	reader := open(t, func(o *Options) { o.Folder = mine.Published() })
	conn := reader.raw(t)
	places := []string{ofTests.files(filepath.Base(other.Folder)), remote + ofTests.Bucket + "/", remote + "another/"}
	for _, place := range places {
		for _, statement := range []string{
			"SELECT count(*) FROM read_blob(" + quoted(place+"**") + ")",
			"SELECT count(*) FROM glob(" + quoted(place+"**") + ")",
			"COPY (SELECT 1) TO " + quoted(place+"leak.csv"),
		} {
			if _, err := conn.ExecContext(t.Context(), statement); err == nil {
				t.Errorf("passed: %s", statement)
			}
		}
	}
	for _, statement := range []string{
		"SET s3_endpoint = 'example.com'", "SET http_proxy = 'example.com'",
		"SELECT * FROM read_csv('https://example.com/x.csv')",
	} {
		if _, err := conn.ExecContext(t.Context(), statement); err == nil {
			t.Errorf("passed: %s", statement)
		}
	}
	// Only the guard refuses this one. If DuckDB closes it, the README has to say so.
	if _, err := conn.ExecContext(t.Context(), "CREATE SECRET another (TYPE s3, KEY_ID 'x', SECRET 'y', SCOPE 's3://another/')"); err != nil {
		t.Errorf("DuckDB closed the secrets: %v", err)
	}
	var secrets string
	if err := conn.QueryRowContext(t.Context(), "SELECT string_agg(secret_string) FROM duckdb_secrets()").Scan(&secrets); err != nil || strings.Contains(secrets, ofTests.Secret) {
		t.Errorf("DuckDB tells the key: %v", err)
	}
	if message := reader.hidden("Cannot open " + ofTests.files(filepath.Base(mine.Folder)) + "x with " + ofTests.Secret); message != "Cannot open x with " {
		t.Errorf("it says %q", message)
	}
}

func TestAStoreThatRefusesOrIsNotThere(t *testing.T) {
	needsStore(t)
	lake := registry(t)
	for what, change := range map[string]func(*Store){
		"a wrong secret": func(s *Store) { s.Secret = "wrong-secret-4711" },
		"a wrong key":    func(s *Store) { s.Key = "wrong-key-4711" },
		"nobody":         func(s *Store) { s.Endpoint = "127.0.0.1:1" },
	} {
		o := writing()
		o.Store = new(*ofTests)
		change(o.Store)
		arrive(t, lake, "late", "1.json.gz", "SELECT 9000 AS id, 'Late' AS name, 'late@example.com' AS email")
		outcome := Carry(t.Context(), lake, o, Order{Deliver: &Delivery{Run: "late", Table: "people", Mode: Append, Files: []string{"1.json.gz"},
			Columns: []Field{{"id", "BIGINT"}, {"name", "VARCHAR"}, {"email", "VARCHAR"}}}})
		if outcome.Failure == nil || outcome.Failure.Code != "store" || outcome.Status != 503 || outcome.Failure.Message != "The store of the files did not answer." {
			t.Errorf("%s gave %+v", what, outcome.Failure)
		}
	}
	shows(t, lake, "SELECT count(*) FROM people", "[[5002]]")
	if receipt, err := deliver(t, lake, Delivery{Run: "late", Table: "people", Mode: Append, Files: []string{"1.json.gz"},
		Columns: []Field{{"id", "BIGINT"}, {"name", "VARCHAR"}, {"email", "VARCHAR"}}}); err != nil || receipt.Rows != 5003 {
		t.Errorf("when it came back it gave %+v, %v", receipt, err)
	}
}

// A backup that is restored beside the installation has the same lakes, and an older catalog of them.
func TestTheFolderOfAnotherInstallationIsNotTouched(t *testing.T) {
	needsStore(t)
	lake := lakeOf(t)
	as := func(owner, from string) Options {
		o := writing()
		o.Store = new(*ofTests)
		o.Store.Prefix, o.Store.Owner, o.Store.From = "owned/"+filepath.Base(lake.Folder), owner, from

		return o
	}
	send := func(o Options, run string) *Failure {
		arrive(t, lake, run, "1.json.gz", "SELECT 1 AS id, 'x' AS state, NULL::DATE AS day")

		return Carry(t.Context(), lake, o, Order{Deliver: &Delivery{Run: run, Table: "sales", Mode: Append, Columns: sales, Files: []string{"1.json.gz"}}}).Failure
	}
	refused := func(what string, failure *Failure, owner string) {
		t.Helper()
		if failure == nil || failure.Code != "refused" || !strings.Contains(failure.Message, "MD_LAKE_S3_TAKE_FROM="+owner) {
			t.Errorf("%s got %+v", what, failure)
		}
	}
	if failure := send(as("the-first", ""), "one"); failure != nil {
		t.Fatalf("%+v", failure)
	}
	if failure := send(as("the-first", ""), "two"); failure != nil {
		t.Fatalf("%+v", failure)
	}
	refused("a copy that delivers", send(as("a-copy", ""), "three"), "the-first")
	refused("a copy that tidies", Carry(t.Context(), lake, as("a-copy", ""), Order{Tidy: &Tidying{}}).Failure, "the-first")
	refused("a copy that takes it from somebody else", send(as("a-copy", "nobody"), "three"), "the-first")
	if failure := send(as("a-copy", "the-first"), "three"); failure != nil {
		t.Errorf("whoever takes its place got %+v", failure)
	}
	// And if the first one was there after all, it stops.
	refused("the first one", send(as("the-first", ""), "four"), "a-copy")
	if failure := send(as("", ""), "four"); failure == nil {
		t.Error("nobody in particular wrote in it")
	}
}

// Whoever may ask, with the guard: nothing of the bucket is reached, and nothing says where it is.
func TestAQuestionDoesNotReachTheStore(t *testing.T) {
	needsStore(t)
	mine, other := registry(t), registry(t)
	places := []string{ofTests.files(filepath.Base(other.Folder)) + "**", ofTests.files(filepath.Base(mine.Folder)) + "**", ofTests.root() + "mad-lake.json"}
	statements := []string{
		"SELECT * FROM duckdb_secrets()", "SELECT * FROM which_secret('" + places[0] + "', 's3')", "SELECT getenv('MD_LAKE_S3_SECRET')",
		"SELECT current_setting('s3_secret_access_key')", "SELECT * FROM duckdb_settings()",
		"CREATE SECRET mine (TYPE s3, KEY_ID 'x', SECRET 'y')", "DROP SECRET files",
	}
	for _, place := range places {
		for _, function := range []string{"read_text", "read_blob", "read_json", "read_csv", "read_parquet", "glob", "parquet_metadata"} {
			statements = append(statements, "SELECT * FROM "+function+"("+quoted(place)+")")
		}
		statements = append(statements, "SELECT * FROM "+quoted(place), "COPY (SELECT 1) TO "+quoted(place), "COPY people TO "+quoted(place), "ATTACH "+quoted(place)+" AS x")
	}
	reader := open(t, func(o *Options) { o.Folder = mine.Published() })
	secrets := []string{ofTests.Secret, ofTests.Key, ofTests.Endpoint, ofTests.Bucket + "/", remote}
	for _, statement := range statements {
		_, err := reader.Query(t.Context(), statement, nil, 10)
		var refused *Refused
		if !errors.As(err, &refused) {
			t.Errorf("%s gave %v", statement, err)

			continue
		}
		_, failure := why(t.Context(), err, reader.hidden)
		for _, secret := range secrets {
			// A name that is not a table is repeated as it was asked.
			if strings.Contains(failure.Message, secret) && !strings.Contains(statement, secret) {
				t.Errorf("%s was told %q", statement, failure.Message)
			}
		}
	}
	shows(t, mine, "SELECT count(*) FROM people", "[[5002]]")
}

// between is a network that can be cut, in front of the store.
type between struct {
	net.Listener
	mu    sync.Mutex
	conns []net.Conn
	left  int64 // that may still be sent, before it is cut
	cut   bool
}

func inFront(t *testing.T) (*between, *Store) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	b := &between{Listener: listener, left: math.MaxInt64}
	t.Cleanup(func() { listener.Close(); b.set(0) })
	go func() {
		for {
			client, err := listener.Accept()
			if err != nil {
				return
			}
			go b.carry(client)
		}
	}()
	store := new(*ofTests)
	_, port, _ := net.SplitHostPort(listener.Addr().String())
	store.Endpoint = "localhost:" + port

	return b, store
}

func (b *between) carry(client net.Conn) {
	b.mu.Lock()
	cut := b.cut
	b.mu.Unlock()
	if cut {
		client.Close()

		return
	}
	server, err := net.Dial("tcp", ofTests.Endpoint)
	if err != nil {
		client.Close()

		return
	}
	b.mu.Lock()
	b.conns = append(b.conns, client, server)
	b.mu.Unlock()
	go io.Copy(client, server)
	part := make([]byte, 16<<10)
	for {
		n, err := client.Read(part)
		if err != nil {
			break
		}
		b.mu.Lock()
		b.left -= int64(n)
		over := b.left < 0
		b.mu.Unlock()
		if over {
			b.set(0)

			return
		}
		if _, err := server.Write(part[:n]); err != nil {
			break
		}
	}
	client.Close()
	server.Close()
}

// set says how much more may be sent. With nothing, what is open is cut too.
func (b *between) set(left int64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.left, b.cut = left, left == 0
	if b.cut {
		for _, conn := range b.conns {
			conn.Close()
		}
		b.conns = nil
	}
}

func TestTheStoreGoesAwayInTheMiddleOfADelivery(t *testing.T) {
	needsStore(t)
	lake := registry(t)
	network, store := inFront(t)
	o := writing()
	o.Store = store
	arrive(t, lake, "large", "1.json.gz", "SELECT range AS id, md5(range::VARCHAR) AS name, md5((range + 1)::VARCHAR) AS email FROM range(300000)")
	large := Order{Deliver: &Delivery{Run: "large", Table: "people", Mode: Replace, Files: []string{"1.json.gz"},
		Columns: []Field{{"id", "BIGINT"}, {"name", "VARCHAR"}, {"email", "VARCHAR"}}}}
	before := len(inStore(t, lake))

	network.set(2 << 20) // of some twenty megabytes
	outcome := Carry(t.Context(), lake, o, large)
	if outcome.Failure == nil || outcome.Failure.Code != "store" || outcome.Failure.Message != "The store of the files did not answer." {
		t.Fatalf("it gave %+v", outcome)
	}
	if network.mu.Lock(); !network.cut {
		t.Error("it was not cut in the middle, so this proves nothing")
	}
	network.mu.Unlock()
	reader := open(t, func(asked *Options) { asked.Folder, asked.Store = lake.Published(), store })
	ask := func() (string, *Failure) {
		answer, err := reader.Query(t.Context(), "SELECT count(*), max(id), max(name) FROM people", nil, 1)
		if err != nil {
			_, failure := why(t.Context(), err, reader.hidden)

			return "", &failure
		}

		return fmt.Sprint(answer.Rows), nil
	}
	if got, failure := ask(); failure == nil || failure.Code != "store" {
		t.Errorf("without the store a question gave %s, %+v", got, failure)
	}

	network.set(math.MaxInt64)
	const was = "[[5002 7001 Person one]]"
	if got, failure := ask(); got != was {
		t.Errorf("when it came back it gave %s, %+v", got, failure)
	}
	if now := len(inStore(t, lake)); now != before {
		t.Logf("%d files of nobody wait for the tidying", now-before)
	}
	if outcome := Carry(t.Context(), lake, o, large); outcome.Failure != nil || strings.Contains(string(outcome.Answer), `"repeated":true`) {
		t.Fatalf("the same delivery then gave %+v", outcome)
	}
	shows(t, lake, "SELECT count(*), max(id) FROM people", "[[300000 299999]]")
}

// The server is lost, and the backup of yesterday is restored: the catalog is of then, and the bucket is
// of today.
func TestTheCatalogOfYesterdayWithTheBucketOfToday(t *testing.T) {
	needsStore(t)
	lake := registry(t)
	catalog := filepath.Join(lake.Published(), catalogFile)
	if err := settle(t.Context(), catalog); err != nil {
		t.Fatal(err)
	}
	yesterday, err := os.ReadFile(catalog)
	if err != nil {
		t.Fatal(err)
	}
	restore := func() {
		t.Helper()
		if err := errors.Join(os.RemoveAll(lake.Folder), os.MkdirAll(lake.Published(), 0o700), os.WriteFile(catalog, yesterday, 0o600)); err != nil {
			t.Fatal(err)
		}
	}
	do := func(o Options, order Order) (string, *Failure) {
		t.Helper()
		outcome := Carry(t.Context(), lake, o, order)

		return string(outcome.Answer), outcome.Failure
	}
	well := func(o Options, order Order) string {
		t.Helper()
		answer, failure := do(o, order)
		if failure != nil {
			t.Fatalf("%+v", failure)
		}

		return answer
	}
	people := []Field{{"id", "BIGINT"}, {"name", "VARCHAR"}, {"email", "VARCHAR"}}
	send := func(run string, mode Mode, query string) Order {
		t.Helper()
		arrive(t, lake, run, "1.json.gz", query)

		return Order{Deliver: &Delivery{Run: run, Table: "people", Mode: mode, Key: []string{"id"}, Columns: people, Files: []string{"1.json.gz"}}}
	}
	const all = "SELECT count(*) FROM people"
	const notes = "SELECT count(*), min(note) FROM notes"
	tidied := Order{Tidy: &Tidying{Versions: 24 * time.Hour}}

	// A usual day: the table comes again, and the files are tidied.
	today := writing()
	well(today, send("today", Replace, "SELECT range AS id, 'New' AS name, 'n@example.com' AS email FROM range(10)"))
	well(today, tidied)
	restore()
	restored := writing()
	shows(t, lake, all, "[[5002]]")
	shows(t, lake, notes, "[[3 call ana.aaaa@example.com on Monday]]")
	if got := well(restored, Order{Lost: true}); got != "[]" {
		t.Errorf("a day after the backup the files of %s are gone", got)
	}

	// Somebody was erased after the backup, which leaves no file of before.
	well(today, Order{Erase: &Erasure{Signs: []Sign{{"people", "email", person}}}})
	restore()
	reader := open(t, func(o *Options) { o.Folder = lake.Published() })
	_, err = reader.Query(t.Context(), "SELECT count(*), max(name) FROM people", nil, 1)
	if _, failure := why(t.Context(), err, reader.hidden); failure.Code != "lost" || !strings.Contains(failure.Message, "makes it again") {
		t.Errorf("a question got %+v", failure)
	}
	if got, failure := do(restored, send("some", Update, "SELECT 1 AS id, 'One' AS name, 'one@example.com' AS email")); failure == nil || failure.Code != "lost" {
		t.Errorf("some rows for a table without its files gave %s, %+v", got, failure)
	}
	if got := well(restored, Order{Lost: true}); !strings.Contains(got, `"people"`) {
		t.Errorf("it lost %s", got)
	}
	// Some rows are not taken for all of them after that either, and whoever was erased can be again.
	if _, failure := do(restored, send("some", Update, "SELECT 1 AS id, 'One' AS name, 'one@example.com' AS email")); failure == nil || failure.Code != "lost" {
		t.Errorf("and after it was noticed %+v", failure)
	}
	well(restored, Order{Erase: &Erasure{Signs: []Sign{{"people", "email", person}}}})
	well(restored, tidied)

	well(restored, send("whole", Replace, "SELECT range AS id, 'Again' AS name, 'a@example.com' AS email FROM range(4000)"))
	shows(t, lake, all, "[[4000]]")
	if got := well(restored, Order{Lost: true}); strings.Contains(got, `"people"`) {
		t.Errorf("after all of its rows came again it lost %s", got)
	}
	well(restored, send("then", Update, "SELECT 4000 AS id, 'Next' AS name, 'x@example.com' AS email"))
	shows(t, lake, all, "[[4001]]")
	well(restored, tidied)
}

func TestMoving(t *testing.T) {
	needsStore(t)
	onDisk := writing()
	onDisk.Store = nil
	lake := lakeOf(t)
	arrive(t, lake, "one", "1.json.gz", "SELECT range AS id, 'Person ' || range AS name, 'p' || range || '@example.com' AS email FROM range(5000)")
	people := []Field{{"id", "BIGINT"}, {"name", "VARCHAR"}, {"email", "VARCHAR"}}
	first := Order{Deliver: &Delivery{Run: "one", Table: "people", Mode: Replace, Columns: people, Files: []string{"1.json.gz"}}}
	do := func(o Options, order Order) string {
		t.Helper()
		outcome := Carry(t.Context(), lake, o, order)
		if outcome.Failure != nil {
			t.Fatalf("%+v", outcome.Failure)
		}

		return string(outcome.Answer)
	}
	do(onDisk, first)
	const what = "SELECT count(*), sum(id), min(email), max(name) FROM people"
	const want = "[[5000 12497500 p0@example.com Person 999]]"

	// The store is chosen, and the lake is still on the disk.
	do(writing(), Order{Tidy: &Tidying{}})
	shows(t, lake, what, want)
	if files := inStore(t, lake); len(files) > 0 {
		t.Errorf("it went away by itself: %v", files)
	}

	// Somebody gave up before the end.
	do(writing(), Order{Move: InStore})
	if files := inStore(t, lake); len(files) == 0 {
		t.Error("nothing was copied")
	}
	shows(t, lake, what, want)
	do(writing(), Order{Tidy: &Tidying{}})
	if files := inStore(t, lake); len(files) > 0 {
		t.Errorf("the copy that nobody uses is still there: %v", files)
	}
	shows(t, lake, what, want)

	change := func(to string) {
		t.Helper()
		if got := do(writing(), Order{Move: to}); got != `{"moved":true,"tables":1,"rows":5000}` {
			t.Errorf("it moved %s", got)
		}
		if err := lake.Switch(t.Context()); err != nil {
			t.Fatal(err)
		}
		shows(t, lake, what, want)
	}
	files := filepath.Join(lake.Published(), "files")
	change(InStore)
	do(writing(), Order{Tidy: &Tidying{}})
	if _, left := size(t, files); left > 0 || len(inStore(t, lake)) == 0 {
		t.Errorf("%d files are on the disk after it moved", left)
	}
	if again := do(writing(), first); !strings.Contains(again, `"repeated":true`) {
		t.Errorf("a delivery of before was written again: %s", again)
	}
	change(Disk)
	do(writing(), Order{Tidy: &Tidying{}})
	if left := inStore(t, lake); len(left) > 0 {
		t.Errorf("they are still in the store: %v", left)
	}
	if _, err := os.Stat(filepath.Join(lake.Folder, storedFile)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("nothing is in the store, and there is a count of it (%v)", err)
	}

	// A file of nobody is not deleted, and not used.
	strange := ofTests.files(filepath.Base(lake.Folder)) + "strange.csv"
	if _, err := theStore(t).Exec("COPY (SELECT 1) TO " + quoted(strange)); err != nil {
		t.Fatal(err)
	}
	if failure := Carry(t.Context(), lake, writing(), Order{Move: InStore}).Failure; failure == nil || failure.Code != "refused" {
		t.Errorf("over the files of another it gave %+v", failure)
	}
	if left := inStore(t, lake); len(left) != 1 {
		t.Errorf("the file of another is not there any more: %v", left)
	}
}

// Killed anywhere, the lake is whole in one of the places, and asking again moves it.
func TestKillingTheOneWhoMoves(t *testing.T) {
	needsStore(t)
	lake := registry(t)
	const what = "SELECT count(*), count(DISTINCT id), max(email) FROM people"
	answer := func() string {
		t.Helper()
		got, err := open(t, func(o *Options) { o.Folder = lake.Published() }).Query(t.Context(), what, nil, 1)
		if err != nil {
			t.Fatal(err)
		}

		return fmt.Sprint(got.Rows)
	}
	before := answer()
	for _, to := range []string{Disk, InStore} {
		killed := 0
		for alive := 20 * time.Millisecond; ; alive += 40 * time.Millisecond {
			outcome := order(t, lake, Order{Move: to}, alive)
			if got := answer(); got != before {
				t.Fatalf("after %d kills it has %s, and not %s", killed, got, before)
			}
			if outcome != nil {
				if outcome.Failure != nil {
					t.Fatalf("%+v", outcome.Failure)
				}

				break
			}
			if killed++; alive > time.Minute {
				t.Fatal("it never ends")
			}
		}
		if killed == 0 {
			t.Error("it was not killed: this proves nothing")
		}
		if err := lake.Switch(t.Context()); err != nil {
			t.Fatal(err)
		}
		if got := answer(); got != before {
			t.Errorf("in the %s it has %s, and not %s", to, got, before)
		}
	}
}

// Whoever is erased between the move and the tidying is erased from the place of before too, and a
// server may stop at any point of it.
func TestErasingReachesThePlaceOfBefore(t *testing.T) {
	needsStore(t)
	for _, to := range []string{InStore, Disk} {
		for _, switched := range []bool{true, false} {
			o := writing()
			if to == InStore {
				o.Store = nil
			}
			lake := lakeOf(t)
			people := []Field{{"id", "BIGINT"}, {"email", "VARCHAR"}}
			arrive(t, lake, "one", "1.json.gz", "SELECT range AS id, 'p' || range || '@example.com' AS email FROM range(100) UNION ALL SELECT 7000, '"+person+"'")
			if outcome := Carry(t.Context(), lake, o, Order{Deliver: &Delivery{Run: "one", Table: "people", Mode: Replace, Columns: people, Files: []string{"1.json.gz"}}}); outcome.Failure != nil {
				t.Fatalf("%+v", outcome.Failure)
			}
			if outcome := Carry(t.Context(), lake, writing(), Order{Move: to}); outcome.Failure != nil {
				t.Fatalf("%+v", outcome.Failure)
			}
			if switched {
				if err := lake.Switch(t.Context()); err != nil {
					t.Fatal(err)
				}
			}
			erase := Order{Erase: &Erasure{Signs: []Sign{{"people", "email", person}}}}
			for alive := 20 * time.Millisecond; order(t, lake, erase, alive) == nil; alive += 60 * time.Millisecond {
				if alive > time.Minute {
					t.Fatal("it never ends")
				}
			}
			if left := remains(t, lake, person); len(left) > 0 {
				t.Errorf("to the %s (switched: %t) she is still in %v", to, switched, left)
			}
			for _, name := range []string{leftFile, movingFile} {
				if _, err := os.Stat(filepath.Join(lake.Published(), name)); err == nil {
					t.Errorf("to the %s (switched: %t) there is still a %s", to, switched, name)
				}
			}
			shows(t, lake, "SELECT count(*) FROM people", "[[100]]")
		}
	}
}

// A folder that came from a backup may have both catalogs, of the same place, and a process may
// have died between the two names.
func TestWhatIsLeftIsNeverTheLakeItself(t *testing.T) {
	lake := registry(t)
	catalog, left := filepath.Join(lake.Published(), catalogFile), filepath.Join(lake.Published(), leftFile)
	for what, prepare := range map[string]func() error{
		"another name": func() error { return os.Link(catalog, left) },
		"a copy": func() error {
			if err := settle(context.Background(), catalog); err != nil {
				return err
			}
			body, err := os.ReadFile(catalog)
			if err != nil {
				return err
			}

			return os.WriteFile(left, body, 0o600)
		},
	} {
		if err := prepare(); err != nil {
			t.Fatal(err)
		}
		if outcome := Carry(t.Context(), lake, writing(), Order{Tidy: &Tidying{}}); outcome.Failure != nil {
			t.Fatalf("%s: %+v", what, outcome.Failure)
		}
		if _, err := os.Stat(left); err == nil {
			t.Errorf("%s is still there", what)
		}
		shows(t, lake, "SELECT count(*) FROM people", "[[5002]]")
	}
}
