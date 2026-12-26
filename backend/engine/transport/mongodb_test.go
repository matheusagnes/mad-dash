package transport

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// documents is a server of MongoDB that only knows how to be read. It says what it was asked,
// and stops where a test wants it to.
type documents struct {
	collections map[string][]bson.D
	fails       map[string]bson.D // the answer to a command
	wait        func(command string) <-chan struct{}

	mu    sync.Mutex
	asked []bson.M
	names []string // of every command
	raw   []bson.Raw
}

func (d *documents) serve(t *testing.T) Source {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	go func() {
		for {
			connection, err := listener.Accept()
			if err != nil {
				return
			}
			go d.talk(connection)
		}
	}()
	port := listener.Addr().(*net.TCPAddr).Port

	return Source{Engine: MongoDB, Host: "127.0.0.1", Port: port, Database: "shop", ReadOnly: true}
}

func (d *documents) talk(connection net.Conn) {
	defer connection.Close()
	const message, query, reply = 2013, 2004, 1
	for {
		head := make([]byte, 16)
		if _, err := io.ReadFull(connection, head); err != nil {
			return
		}
		size := binary.LittleEndian.Uint32(head)
		if size < 16 || size > 1<<20 { // the greeting of TLS
			return
		}
		body := make([]byte, size-16)
		if _, err := io.ReadFull(connection, body); err != nil {
			return
		}
		kind := binary.LittleEndian.Uint32(head[12:])
		// The flags and the kind of the section, or the flags, the name of the collection, and two numbers.
		start := 5
		if kind == query {
			start = 4 + slices.Index(body[4:], 0) + 1 + 8
		}
		answer, _ := bson.Marshal(d.answer(bson.Raw(body[start:])))
		written, kindOfAnswer := make([]byte, 5), uint32(message)
		if kind == query {
			written, kindOfAnswer = make([]byte, 20), reply
			binary.LittleEndian.PutUint32(written[16:], 1)
		}
		written = append(written, answer...)
		out := make([]byte, 16, 16+len(written))
		binary.LittleEndian.PutUint32(out, uint32(16+len(written)))
		copy(out[8:12], head[4:8])
		binary.LittleEndian.PutUint32(out[12:], kindOfAnswer)
		if _, err := connection.Write(append(out, written...)); err != nil {
			return
		}
	}
}

func (d *documents) answer(raw bson.Raw) bson.D {
	first, err := raw.IndexErr(0)
	if err != nil {
		return bson.D{{Key: "ok", Value: 0}}
	}
	command := strings.ToLower(first.Key())
	name, _ := first.Value().StringValueOK()
	d.mu.Lock()
	d.names, d.raw = append(d.names, command), append(d.raw, slices.Clone(raw))
	d.mu.Unlock()
	if d.wait != nil {
		if until := d.wait(command); until != nil {
			<-until
		}
	}
	if failed := d.fails[command]; failed != nil {
		return failed
	}
	good := bson.E{Key: "ok", Value: 1}
	cursor := func(found []bson.D) bson.D {
		return bson.D{good, {Key: "cursor", Value: bson.D{{Key: "id", Value: int64(0)}, {Key: "ns", Value: "shop.x"}, {Key: "firstBatch", Value: found}}}}
	}
	switch command {
	case "hello", "ismaster":
		return bson.D{good, {Key: "helloOk", Value: true}, {Key: "isWritablePrimary", Value: true}, {Key: "ismaster", Value: true},
			{Key: "maxBsonObjectSize", Value: 16 << 20}, {Key: "maxMessageSizeBytes", Value: 48_000_000}, {Key: "maxWriteBatchSize", Value: 100_000},
			{Key: "minWireVersion", Value: 0}, {Key: "maxWireVersion", Value: 21}}
	case "buildinfo":
		return bson.D{good, {Key: "version", Value: "8.0.4"}}
	case "listcollections":
		found := []bson.D{}
		for name := range d.collections {
			found = append(found, bson.D{{Key: "name", Value: name}, {Key: "type", Value: "collection"}, {Key: "options", Value: bson.D{}}, {Key: "info", Value: bson.D{}}})
		}

		return cursor(found)
	case "count":
		return bson.D{good, {Key: "n", Value: len(d.collections[name])}}
	case "find":
		var asked bson.M
		bson.Unmarshal(raw, &asked)
		d.mu.Lock()
		d.asked = append(d.asked, asked)
		d.mu.Unlock()
		found := slices.Clone(d.collections[name])
		if asked["sort"] != nil {
			slices.Reverse(found)
		}
		if limit, _ := asked["limit"].(int64); limit > 0 && int(limit) < len(found) {
			found = found[:limit]
		}

		return cursor(found)
	}

	return bson.D{good}
}

// read are the times that whole documents were asked of a collection, and not a few to know
// what is in them.
func (d *documents) read(name string) []bson.M {
	d.mu.Lock()
	defer d.mu.Unlock()

	return slices.DeleteFunc(slices.Clone(d.asked), func(asked bson.M) bool { return asked["find"] != name || asked["projection"] == nil })
}

var shopDocuments = map[string][]bson.D{
	"orders": {
		{
			{Key: "_id", Value: bson.ObjectID{1, 2, 3}}, {Key: "customer", Value: int32(1)}, {Key: "total", Value: 10.5},
			{Key: "paid", Value: true}, {Key: "day", Value: time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC)},
			{Key: "sold_at", Value: time.Date(2026, 1, 5, 23, 30, 0, 123e6, time.UTC)},
			{Key: "address", Value: bson.D{{Key: "city", Value: "Recife"}, {Key: "geo", Value: bson.D{{Key: "lat", Value: int64(8)}}}}},
			{Key: "tags", Value: bson.A{"new", int32(2), bson.D{{Key: "a", Value: nil}}}},
			{Key: "mixed", Value: int32(7)}, {Key: "2nd line", Value: "x"},
		},
		{
			{Key: "_id", Value: bson.ObjectID{4, 5, 6}}, {Key: "customer", Value: int64(2)}, {Key: "total", Value: int32(20)},
			{Key: "paid", Value: false}, {Key: "day", Value: time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)},
			{Key: "address", Value: nil}, {Key: "address_city", Value: "taken"}, {Key: "mixed", Value: "seven"},
			{Key: "Customer", Value: "another"},
		},
	},
	"customers": {
		{{Key: "_id", Value: int32(1)}, {Key: "name", Value: "Ana"}, {Key: "credit", Value: decimal("12345678901234.10")}},
		{{Key: "_id", Value: int32(2)}, {Key: "name", Value: "Bia"}, {Key: "credit", Value: nil}},
	},
	"Names": {{{Key: "_id", Value: 1}}}, "names": {{{Key: "_id", Value: 1}}},
}

func decimal(text string) bson.Decimal128 {
	number, _ := bson.ParseDecimal128(text)

	return number
}

// eachMongoDB tries the server above, and a real one when there is one.
func eachMongoDB(t *testing.T, test func(t *testing.T, source Source)) {
	t.Run("simulated", func(t *testing.T) { test(t, (&documents{collections: shopDocuments}).serve(t)) })
	t.Run("real", func(t *testing.T) {
		if os.Getenv("MD_TEST_MONGODB") == "" {
			t.Skip("needs MD_TEST_MONGODB")
		}
		source := servers(t)["mongodb"]
		source.Database = "t" + strconv.FormatInt(time.Now().UnixNano(), 36)
		client, err := mongo.Connect(options.Client().SetHosts([]string{source.address(27017)}).SetDirect(true).
			SetAuth(options.Credential{Username: source.Username, Password: source.Password, AuthSource: "admin"}))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			client.Database(source.Database).Drop(context.Background())
			client.Disconnect(context.Background())
		})
		for name, documents := range shopDocuments {
			if _, err := client.Database(source.Database).Collection(name).InsertMany(t.Context(), documents); err != nil {
				t.Fatal(err)
			}
		}
		test(t, source)
	})
}

func TestDocumentsAreTables(t *testing.T) {
	eachMongoDB(t, func(t *testing.T, source Source) {
		pools := open(t, quick)
		schema, err := pools.Schema(t.Context(), source, true)
		if err != nil {
			t.Fatal(err)
		}
		// Two names that only differ in the case of the letters are the same one in SQL.
		if len(schema.Tables) != 2 || schema.Tables[0].Name != "customers" || *schema.Tables[0].RowCount != 2 {
			t.Fatalf("%+v", schema.Tables)
		}
		var columns []string
		for _, column := range schema.Tables[1].Columns {
			columns = append(columns, column.Name+" "+column.Type)
		}
		want := []string{
			"_id TEXT", "customer_2 INTEGER", "total REAL", "paid BOOLEAN", "day DATE", "sold_at DATETIME", "address_city_2 TEXT", "address_geo_lat INTEGER",
			"tags JSON", "mixed TEXT", "_2nd_line TEXT", "address TEXT", "address_city TEXT", "Customer TEXT",
		}
		slices.Sort(columns)
		slices.Sort(want)
		if !slices.Equal(columns, want) {
			t.Errorf("got  %q\nwant %q", columns, want)
		}

		for query, want := range map[string][][]any{
			"SELECT count(*) FROM orders": {{int64(2)}},
			"SELECT total, paid, day, sold_at, address_geo_lat FROM orders ORDER BY total": {
				{10.5, int64(1), "2026-01-05", "2026-01-05 23:30:00.123", int64(8)}, {20.0, int64(0), "2026-02-01", nil, nil},
			},
			"SELECT tags, mixed, _2nd_line FROM orders ORDER BY total":                                                      {{`["new",2,{"a":null}]`, "7", "x"}, {nil, "seven", nil}},
			"SELECT _id FROM orders WHERE day < '2026-01-31'":                                                               {{"010203000000000000000000"}},
			"SELECT name, credit FROM customers WHERE name = 'Ana'":                                                         {{"Ana", 12345678901234.1}},
			"SELECT c.name, sum(o.mixed) AS s FROM orders o JOIN customers c ON c._id = o.customer_2 GROUP BY 1 ORDER BY 1": {{"Ana", int64(7)}, {"Bia", 0.0}},
			"SELECT total FROM orders WHERE total > 10 ORDER BY total LIMIT 1":                                              {{10.5}},
		} {
			if got := run(t, pools, source, query).Rows; !reflect.DeepEqual(got, want) {
				t.Errorf("%s\ngot  %#v\nwant %#v", query, got, want)
			}
		}
		if got := run(t, pools, source, "SELECT name FROM customers LIMIT 1").Rows; len(got) != 1 {
			t.Errorf("the first one: %v", got)
		}
		if status, err := pools.Ping(t.Context(), source); err != nil || !strings.Contains(status.Version, ".") {
			t.Errorf("%+v, %v", status, err)
		}
	})
}

func TestNothingChangesThroughADocument(t *testing.T) {
	eachMongoDB(t, func(t *testing.T, source Source) {
		pools := open(t, quick)
		source.ReadOnly = false // it is the same: there is no way to write
		for _, query := range []string{
			"DELETE FROM orders", "INSERT INTO customers (name) VALUES ('x')", "UPDATE orders SET total = 0", "DROP TABLE orders",
			"CREATE TABLE a (b)", "ATTACH '/etc/passwd' AS x", "SELECT load_extension('x')", "PRAGMA query_only = 0", "VACUUM INTO '/tmp/x'",
		} {
			if _, err := pools.Run(t.Context(), source, query); err == nil {
				t.Errorf("it ran: %s", query)
			}
		}
		if got := run(t, pools, source, "SELECT count(*), sum(total) FROM orders").Rows; !reflect.DeepEqual(got, [][]any{{int64(2), 30.5}}) {
			t.Errorf("%v", got)
		}
	})
}

// What a person writes stays here, so there is nothing to find in what MongoDB is asked.
func TestMongoDBIsOnlyEverAskedToFind(t *testing.T) {
	server := &documents{collections: shopDocuments}
	source, pools := server.serve(t), open(t, quick)
	source.ReadOnly = false
	for _, query := range []string{
		"SELECT total FROM orders WHERE tags = '{\"$where\": \"sleep(1000)\"}'",
		"SELECT '$out', '$merge', '$function' FROM orders",
		`SELECT "$where" FROM orders`,
		"SELECT * FROM aggregate",
		"SELECT * FROM mapReduce('orders')",
		"SELECT * FROM orders WHERE $where = 'this.total > 1'",
		"WITH x AS (SELECT * FROM orders) SELECT count(*) FROM x WHERE total > 1",
		"INSERT INTO orders SELECT * FROM orders",
		"DELETE FROM orders",
	} {
		pools.Run(t.Context(), source, query)
	}
	if _, err := pools.Schema(t.Context(), source, true); err != nil {
		t.Fatal(err)
	}
	server.mu.Lock()
	defer server.mu.Unlock()
	if !slices.Contains(server.names, "find") {
		t.Fatal("nothing was asked")
	}
	for i, name := range server.names {
		if !slices.Contains([]string{"hello", "ismaster", "listcollections", "find", "count", "buildinfo", "endsessions"}, name) {
			t.Errorf("it was asked to %s", name)
		}
		if name != "find" {
			continue
		}
		if filter, err := server.raw[i].LookupErr("filter"); err == nil && !bytes.Equal(filter.Value, bson.Raw{5, 0, 0, 0, 0}) {
			t.Errorf("a condition went with it: %s", filter)
		}
		for _, word := range []string{"$where", "$out", "$merge", "$function", "sleep"} {
			if strings.Contains(server.raw[i].String(), word) {
				t.Errorf("%s got there: %s", word, server.raw[i])
			}
		}
	}
}

func TestOnlyTheFieldsOfTheQuestionAreRead(t *testing.T) {
	server := &documents{collections: shopDocuments}
	source, pools := server.serve(t), open(t, quick)
	run(t, pools, source, "SELECT sum(total) FROM orders WHERE address_geo_lat = 8")
	if got, want := server.read("orders"), (bson.D{{Key: "total", Value: int32(1)}, {Key: "address.geo.lat", Value: int32(1)}, {Key: "_id", Value: int32(0)}}); len(got) != 1 || !reflect.DeepEqual(got[0]["projection"], want) {
		t.Errorf("got  %v\nwant %v", got, want)
	}
	if got := server.read("customers"); len(got) > 0 {
		t.Errorf("it is not in the question: %v", got)
	}

	// The next ones are answered with the same documents, until one asks for another field.
	var together sync.WaitGroup
	for range 5 {
		together.Go(func() { pools.Run(t.Context(), source, "SELECT max(total) FROM orders") })
	}
	together.Wait()
	if got := server.read("orders"); len(got) != 1 {
		t.Errorf("read %d times", len(got))
	}
	run(t, pools, source, "SELECT max(day) FROM orders")
	run(t, pools, source, "SELECT max(total) FROM orders")
	if got := server.read("orders"); len(got) != 2 {
		t.Errorf("read %d times", len(got))
	}

	// The first rows need only that many documents.
	run(t, pools, source, "SELECT total, paid FROM orders LIMIT 1")
	if got := server.read("orders"); len(got) != 3 || got[2]["limit"] != int64(2) {
		t.Errorf("%v", got)
	}
}

func TestACollectionWithTooManyDocuments(t *testing.T) {
	few := quick
	few.Documents = 1
	pools := open(t, few)
	source := (&documents{collections: shopDocuments}).serve(t)
	for range 2 {
		if _, err := pools.Run(t.Context(), source, "SELECT sum(total) FROM orders"); ReasonOf(err) != TooManyDocuments {
			t.Errorf("a wrong sum is worse than none: %v", err)
		}
	}
	if got := run(t, pools, source, "SELECT total FROM orders LIMIT 1").Rows; len(got) != 1 {
		t.Errorf("%v", got)
	}
}

// A question may join many collections, and many people may ask at the same time.
func TestDocumentsHaveALimitInMemory(t *testing.T) {
	usual := mongoHolds
	defer func() { mongoHolds = usual }()
	before := mongoHeld.Load()
	ask := func(query string) error {
		pools := open(t, quick)
		_, err := pools.Run(t.Context(), (&documents{collections: shopDocuments}).serve(t), query)

		return err
	}
	const one, both = "SELECT sum(total) FROM orders", "SELECT sum(o.total) FROM orders o, customers c"
	pools := open(t, quick)
	source := (&documents{collections: shopDocuments}).serve(t)
	run(t, pools, source, one)
	orders := mongoHeld.Load() - before
	if orders <= 0 {
		t.Fatal("the documents are not counted")
	}
	pools.Close()

	mongoHolds.question = orders
	if err := ask(one); err != nil {
		t.Errorf("one collection fits: %v", err)
	}
	if err := ask(both); ReasonOf(err) != TooManyDocuments {
		t.Errorf("two of them do not: %v", err)
	}
	mongoHolds = usual
	mongoHolds.server = before + orders - 1
	if err := ask(one); ReasonOf(err) != TooManyDocuments {
		t.Errorf("the server is full: %v", err)
	}
	mongoHolds.server = usual.server
	if err := ask(both); err != nil {
		t.Errorf("there is room again: %v", err)
	}
}

// Who asked first may leave the page while the others wait for the same documents.
func TestWhoGivesUpDoesNotStopTheOthers(t *testing.T) {
	began, release := make(chan struct{}), make(chan struct{})
	finds := 0
	var mu sync.Mutex
	server := &documents{collections: shopDocuments, wait: func(command string) <-chan struct{} {
		if command != "find" {
			return nil
		}
		mu.Lock()
		defer mu.Unlock()
		if finds++; finds != 3 { // the two before are to know the fields
			return nil
		}
		close(began)

		return release
	}}
	source, pools := server.serve(t), open(t, quick)
	first, leave := context.WithCancel(t.Context())
	defer leave()
	failed := make(chan error, 1)
	go func() {
		_, err := pools.Run(first, source, "SELECT sum(total) FROM orders")
		failed <- err
	}()
	<-began
	answered := make(chan error, 1)
	go func() {
		result, err := pools.Run(t.Context(), source, "SELECT sum(total) FROM orders")
		if err == nil && result.Rows[0][0] != 30.5 {
			err = fmt.Errorf("%v", result.Rows)
		}
		answered <- err
	}()
	time.Sleep(50 * time.Millisecond)
	leave()
	if err := <-failed; !errors.Is(err, context.Canceled) {
		t.Errorf("%v", err)
	}
	close(release)
	if err := <-answered; err != nil {
		t.Error(err)
	}
}

func TestWhyMongoDBRefuses(t *testing.T) {
	refusal := func(code int32, name string) bson.D {
		return bson.D{{Key: "ok", Value: 0}, {Key: "errmsg", Value: "no"}, {Key: "code", Value: code}, {Key: "codeName", Value: name}}
	}
	for _, c := range []struct {
		server *documents
		change func(source *Source)
		want   Reason
	}{
		{server: &documents{fails: map[string]bson.D{"listcollections": refusal(13, "Unauthorized")}}, want: PermissionDenied},
		{server: &documents{fails: map[string]bson.D{"listcollections": refusal(50, "MaxTimeMSExpired")}}, want: TimedOut},
		{server: &documents{collections: map[string][]bson.D{}}, want: UnknownDatabase},
		{server: &documents{fails: map[string]bson.D{"saslstart": refusal(18, "AuthenticationFailed")}, collections: shopDocuments},
			change: func(source *Source) { source.Username, source.Password = "ana", "wrong" }, want: AuthFailed},
		{server: &documents{collections: shopDocuments}, change: func(source *Source) { source.TLS.Mode = VerifyFull }, want: TLSFailed},
		{server: &documents{}, change: func(source *Source) { source.Port = 1 }, want: ConnectionRefused},
		{server: &documents{}, change: func(source *Source) { source.Host = "nobody.invalid" }, want: HostUnresolved},
	} {
		source := c.server.serve(t)
		if c.change != nil {
			c.change(&source)
		}
		hurried := quick
		hurried.Connect = time.Second
		_, err := open(t, hurried).Ping(t.Context(), source)
		if got := ReasonOf(err); got != c.want {
			t.Errorf("got %q, want %q: %v", got, c.want, err)
		}
	}

	source := Source{Engine: MongoDB, SRV: true, Host: "group.example/?tlsInsecure=true", Database: "shop"}
	if _, err := open(t, quick).Ping(t.Context(), source); err == nil || !strings.Contains(err.Error(), "other characters") {
		t.Errorf("the host has settings in it: %v", err)
	}
}

func TestHowManyDocumentsAreEnough(t *testing.T) {
	for query, want := range map[string]int{
		"SELECT a, b FROM orders LIMIT 50":                           50,
		"select * from \"orders\" as \"o\" limit ?;":                 7,
		"SELECT a FROM orders ORDER BY a LIMIT 50":                   0,
		"SELECT a FROM orders WHERE a = 1 LIMIT 50":                  0,
		"SELECT DISTINCT a FROM orders LIMIT 50":                     0,
		"SELECT count(*) FROM orders LIMIT 50":                       0,
		"SELECT a FROM orders, customers LIMIT 50":                   0,
		"SELECT a FROM orders GROUP BY a LIMIT 50":                   0,
		"SELECT a FROM orders UNION SELECT a FROM customers LIMIT 5": 0,
		"SELECT a FROM orders LIMIT 5 OFFSET 2":                      0,
		"SELECT a FROM orders LIMIT 1000000":                         0,
		"SELECT 1 LIMIT 5":                                           0,
		"WITH x AS (SELECT 1) SELECT a FROM x LIMIT 5":               0,
		"SELECT a FROM orders":                                       0,
	} {
		var args []any
		if strings.Contains(query, "?") {
			args = []any{int64(7)}
		}
		if got := mongoFew(query, args); got != want {
			t.Errorf("%s: %d", query, got)
		}
	}
}
