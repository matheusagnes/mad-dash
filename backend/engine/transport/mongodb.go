package transport

import (
	"cmp"
	"context"
	"crypto/tls"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"net"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/mongo/readpref"
	xdriver "go.mongodb.org/mongo-driver/v2/x/mongo/driver"
	"go.mongodb.org/mongo-driver/v2/x/mongo/driver/topology"
	"modernc.org/sqlite"

	"app/engine/sqltext"
)

const (
	// mongoKept is how long the documents of a collection answer without being read again. The
	// cards of a dashboard ask for the same ones at the same time.
	mongoKept = time.Minute
	// mongoShape is how long what was seen of its fields is good for.
	mongoShape = 5 * time.Minute
	// mongoSample is how many documents are looked at to know the fields, from each end.
	mongoSample = 250
	// mongoCollections is how many one question may read. SQLite opens no more at a time.
	mongoCollections = 10
)

// mongoDB has no SQL. The documents that a question needs, and only the fields of it, become
// rows of a table in memory, and SQLite answers.
type mongoDB struct {
	source   Source
	settings Settings
	free     chan struct{} // for the questions that are answered at the same time

	mu     sync.Mutex
	client *mongo.Client
	names  []mongoName
	looked time.Time
	shapes map[string]*mongoFields
	kept   map[string]*mongoRows
}

type mongoName struct {
	name string
	view bool
}

func openMongoDB(source Source, settings Settings) (engine, error) {
	return &mongoDB{source: source, settings: settings, free: make(chan struct{}, max(1, settings.Open)), shapes: map[string]*mongoFields{}, kept: map[string]*mongoRows{}}, nil
}

func (m *mongoDB) enter(ctx context.Context) (*mongo.Database, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.client == nil {
		asked, err := m.options(ctx)
		if err == nil {
			m.client, err = mongo.Connect(asked)
		}
		if err != nil {
			return nil, &ConnectError{err}
		}
	}

	return m.client.Database(m.source.Database), nil
}

func (m *mongoDB) options(ctx context.Context) (*options.ClientOptions, error) {
	asked := options.Client().SetAppName("mad-dash").SetDialer(mongoDialer(m.settings.Dial)).
		SetServerSelectionTimeout(m.settings.Connect).SetConnectTimeout(m.settings.Connect).
		SetMaxPoolSize(uint64(m.settings.Open)).SetMaxConnIdleTime(m.settings.Idle).
		// A copy answers when there is one, and leaves the main server to who writes.
		SetReadPreference(readpref.SecondaryPreferred())
	source := m.source
	if source.SRV {
		if strings.Trim(strings.ToLower(source.Host), "abcdefghijklmnopqrstuvwxyz0123456789-.") != "" {
			return nil, errors.New("the name of the group has other characters than letters, digits, - and .")
		}
		// The names of the servers are in the DNS, and all of the ones that are found this way
		// have a certificate.
		if asked.ApplyURI("mongodb+srv://" + source.Host + "/"); asked.Validate() != nil {
			return nil, asked.Validate()
		}
		if source.TLS.mode() == Prefer {
			source.TLS.Mode = VerifyFull
		}
	} else {
		// The others of its group may have names that only they know.
		asked.SetHosts([]string{source.address(Ports[MongoDB])}).SetDirect(true)
	}
	encryption, err := source.Encryption()
	if err != nil {
		return nil, err
	}
	switch {
	case encryption == nil:
	case source.SRV:
		encryption.ServerName = "" // each one has its own
	default:
		// The driver only says that it found no server, and not why. And it does not go on
		// without encryption where there is none.
		if err := m.greet(ctx, encryption); err != nil && source.TLS.mode() != Prefer {
			return nil, err
		} else if err != nil {
			encryption = nil
		}
	}
	asked.SetTLSConfig(encryption)
	if source.Username != "" {
		asked.SetAuth(options.Credential{
			Username: source.Username, Password: source.Password, AuthSource: cmp.Or(source.AuthDB, "admin"),
		})
	}

	return asked, asked.Validate()
}

// greet begins a connection with encryption, only to know whether the server takes it.
func (m *mongoDB) greet(ctx context.Context, encryption *tls.Config) error {
	limited, cancel := context.WithTimeout(ctx, m.settings.Connect)
	defer cancel()
	connection, err := m.settings.Dial(limited, "tcp", m.source.address(Ports[MongoDB]))
	if err != nil {
		return err
	}
	defer connection.Close()

	err = tls.Client(connection, encryption).HandshakeContext(limited)
	if errors.Is(err, io.EOF) || errors.Is(err, syscall.ECONNRESET) { // how a server without it answers
		return fmt.Errorf("%w: %w", tls.RecordHeaderError{Msg: "the server does not take TLS"}, err)
	}

	return err
}

type mongoDialer DialFunc

func (d mongoDialer) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	return d(ctx, network, address)
}

// failed says why, in the words of the others.
func (m *mongoDB) failed(ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(ctx.Err(), context.Canceled) {
		return ctx.Err()
	}
	var none topology.ServerSelectionError
	if errors.As(err, &none) {
		for _, server := range none.Desc.Servers {
			if server.LastError != nil {
				err = server.LastError
			}
		}
		var network topology.ConnectionError
		if errors.As(err, &network) && network.Wrapped != nil {
			err = network.Wrapped
		}

		return &ConnectError{err}
	}
	var refused mongo.CommandError
	if inner := (xdriver.Error{}); errors.As(err, &inner) { // of who is entering
		refused = mongo.CommandError{Code: inner.Code, Name: inner.Name, Message: inner.Message}
	}
	if refused.Message != "" || errors.As(err, &refused) {
		answer := &ServerError{MongoDB, 0, cmp.Or(refused.Name, fmt.Sprint(refused.Code)), refused.Message}
		if refused.Name == "AuthenticationFailed" || refused.Name == "AtlasError" {
			return &ConnectError{answer}
		}
		if refused.IsMaxTimeMSExpiredError() {
			return fmt.Errorf("%w: %w", ErrTimeout, answer)
		}

		return answer
	}
	if ctx.Err() == nil && (mongo.IsTimeout(err) || errors.Is(err, context.DeadlineExceeded)) {
		return fmt.Errorf("%w: %w", ErrTimeout, err)
	}

	return err
}

// collections are the ones of the database, without two whose names only differ in the case of
// the letters: SQLite would take one for the other, and the rules about rows are by name.
func (m *mongoDB) collections(ctx context.Context) ([]mongoName, error) {
	m.mu.Lock()
	names, looked := m.names, m.looked
	m.mu.Unlock()
	if time.Since(looked) < mongoKept {
		return names, nil
	}
	database, err := m.enter(ctx)
	if err != nil {
		return nil, err
	}
	found, err := database.ListCollectionSpecifications(ctx, bson.D{}, options.ListCollections().SetAuthorizedCollections(true))
	if err != nil {
		return nil, m.failed(ctx, err)
	}
	times := map[string]int{}
	for _, one := range found {
		times[strings.ToLower(one.Name)]++
	}
	names = nil
	for _, one := range found {
		if times[strings.ToLower(one.Name)] == 1 && !strings.HasPrefix(one.Name, "system.") {
			names = append(names, mongoName{one.Name, one.Type == "view"})
		}
	}
	slices.SortFunc(names, func(a, b mongoName) int { return cmp.Compare(a.name, b.name) })
	m.mu.Lock()
	m.names, m.looked = names, time.Now()
	m.mu.Unlock()

	return names, nil
}

// fields looks at some documents to know what there is in a collection.
func (m *mongoDB) fields(ctx context.Context, from mongoName) (*mongoFields, error) {
	m.mu.Lock()
	known := m.shapes[from.name]
	m.mu.Unlock()
	if known != nil && time.Since(known.at) < mongoShape {
		return known, nil
	}
	database, err := m.enter(ctx)
	if err != nil {
		return nil, err
	}
	seen := newMongoFields()
	look := func(asked *options.FindOptionsBuilder) error {
		cursor, err := database.Collection(from.name).Find(ctx, bson.D{}, asked.SetLimit(mongoSample))
		if err != nil {
			return err
		}
		defer cursor.Close(ctx)
		for cursor.Next(ctx) {
			seen.look(cursor.Current)
		}

		return cursor.Err()
	}
	if err := look(options.Find()); err != nil {
		return nil, m.failed(ctx, err)
	}
	if !from.view {
		// The newest ones may have fields that the first ones did not. Some collections have no
		// such order, and the first ones will do.
		look(options.Find().SetSort(bson.D{{Key: "$natural", Value: -1}}))
	}
	seen.settle()
	m.mu.Lock()
	m.shapes[from.name] = seen
	m.mu.Unlock()

	return seen, ctx.Err()
}

func (m *mongoDB) schema(ctx context.Context, counts bool) (*Schema, error) {
	limited, cancel := context.WithTimeout(ctx, m.settings.Statement)
	defer cancel()
	m.mu.Lock()
	m.looked = time.Time{} // somebody asks because it changed
	clear(m.shapes)
	m.mu.Unlock()
	names, err := m.collections(limited)
	if err != nil {
		return nil, err
	}
	schema := &Schema{Engine: MongoDB, Tables: make([]Table, len(names))}
	errs := make([]error, len(names))
	var group sync.WaitGroup
	free := make(chan struct{}, max(1, m.settings.Open))
	for i, one := range names {
		free <- struct{}{}
		group.Go(func() {
			defer func() { <-free }()
			fields, err := m.fields(limited, one)
			if err != nil {
				errs[i] = err

				return
			}
			table := &schema.Tables[i]
			*table = Table{Name: one.name, Type: "table", Columns: []Field{}, Indexes: []Index{}}
			if one.view {
				table.Type = "view"
			}
			for _, column := range fields.columns {
				table.Columns = append(table.Columns, Field{
					Name: column.name, Type: column.kind, AllowNull: column.name != "_id", IsPrimary: column.name == "_id" && !one.view,
				})
			}
			if counts && !one.view {
				if database, err := m.enter(limited); err == nil {
					if rows, err := database.Collection(one.name).EstimatedDocumentCount(limited); err == nil {
						table.RowCount = &rows
					}
				}
			}
		})
	}
	group.Wait()
	// The ones that this person may not read are left out. The rest is useful without them.
	tables := schema.Tables[:0]
	for i, err := range errs {
		switch {
		case err == nil:
			tables = append(tables, schema.Tables[i])
		case ReasonOf(err) != PermissionDenied:
			return nil, err
		}
	}
	schema.Tables = tables

	return schema, ctx.Err()
}

func (m *mongoDB) version(ctx context.Context) (string, error) {
	limited, cancel := context.WithTimeout(ctx, m.settings.Statement)
	defer cancel()
	database, err := m.enter(limited)
	if err != nil {
		return "", err
	}
	var answer struct{ Version string }
	if err := database.RunCommand(limited, bson.D{{Key: "buildInfo", Value: 1}}).Decode(&answer); err != nil {
		return "", m.failed(ctx, err)
	}
	names, err := m.collections(limited)
	if err != nil {
		return "", err
	}
	if len(names) == 0 {
		// It never says that a database does not exist, only that nothing is in it.
		return "", &ConnectError{&ServerError{MongoDB, 0, "NamespaceNotFound", "the database has no collections"}}
	}

	return answer.Version, nil
}

func (m *mongoDB) run(ctx context.Context, query string, args []any, _ int, to *sink) (*Result, error) {
	started := time.Now()
	limited, cancel := context.WithTimeout(ctx, m.settings.Statement)
	defer cancel()
	select {
	case m.free <- struct{}{}:
		defer func() { <-m.free }()
	case <-limited.Done():
		return nil, m.failed(ctx, limited.Err())
	}
	needs, err := m.needs(limited, query, args)
	if err != nil {
		return nil, m.failed(ctx, err)
	}
	rows := make([]*mongoRows, 0, len(needs))
	defer func() {
		for _, one := range rows {
			one.leave()
		}
	}()
	few, size := mongoFew(query, args), int64(0)
	for _, need := range needs {
		one, err := m.read(limited, need, few)
		if err != nil {
			return nil, m.failed(ctx, err)
		}
		rows = append(rows, one)
		if size += one.size; size > mongoHolds.question {
			return nil, m.failed(ctx, fmt.Errorf("%w: the ones of its collections are too large together", ErrTooManyDocuments))
		}
	}
	memory, err := openRows(m.settings, rows)
	if err != nil {
		return nil, err
	}
	defer memory.close()
	result, err := memory.run(ctx, query, args, 0, to)
	if result != nil {
		result.Took = time.Since(started)
	}

	return result, err
}

func (m *mongoDB) close() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for name, rows := range m.kept {
		rows.leave()
		delete(m.kept, name)
	}
	if m.client != nil {
		limited, cancel := context.WithTimeout(context.Background(), m.settings.Connect)
		defer cancel()
		m.client.Disconnect(limited)
	}
}

// mongoNeed is what a question reads of a collection.
type mongoNeed struct {
	from    mongoName
	fields  *mongoFields
	columns []string
}

// needs asks SQLite what the question reads, with tables that are still empty.
func (m *mongoDB) needs(ctx context.Context, query string, args []any) ([]mongoNeed, error) {
	names, err := m.collections(ctx)
	if err != nil {
		return nil, err
	}
	tokens, err := sqltext.Dialects(MongoDB)[0].Tokens(query)
	if err != nil {
		return nil, err
	}
	written := map[string]bool{}
	for _, token := range tokens {
		written[token.Lower] = true
	}
	var may []mongoNeed
	for _, one := range names {
		if written[strings.ToLower(one.name)] {
			fields, err := m.fields(ctx, one)
			if err != nil {
				return nil, err
			}
			may = append(may, mongoNeed{from: one, fields: fields})
		}
	}

	read := map[string]map[string]bool{}
	settings := m.settings
	settings.Open = 1
	connector, err := sqlite.NewConnector(":memory:")
	if err != nil {
		return nil, err
	}
	empty := openStandard(connector, settings, func(ctx context.Context, connection driver.Conn) (driver.Conn, error) {
		for _, need := range may {
			if err := execute(ctx, connection, mongoTable(need.from.name, need.fields.columns)); err != nil {
				return nil, err
			}
		}
		if err := bound(ctx, connection, settings.Size); err != nil {
			return nil, err
		}
		allowed := sqliteRules(true)

		return connection, connection.(sqlite.AuthorizerRegisterer).RegisterAuthorizer(
			func(action sqlite.AuthorizerActionCode, first, second, database, trigger string) sqlite.AuthorizerReturnCode {
				if action == sqlite.AuthRead {
					if read[first] == nil {
						read[first] = map[string]bool{}
					}
					read[first][second] = true
				}

				return allowed(action, first, second, database, trigger)
			})
	})
	defer empty.close()
	// It is only prepared: without the documents it could still take long.
	if _, err := empty.run(ctx, "EXPLAIN "+query, args, 0, nil); err != nil {
		return nil, err
	}
	var needs []mongoNeed
	for _, need := range may {
		if read[need.from.name] == nil {
			continue
		}
		for _, column := range need.fields.columns {
			if read[need.from.name][column.name] {
				need.columns = append(need.columns, column.name)
			}
		}
		if need.columns == nil { // it only counts them
			need.columns = []string{need.fields.columns[0].name}
		}
		needs = append(needs, need)
	}
	if len(needs) > mongoCollections {
		return nil, fmt.Errorf("a question may read %d collections of MongoDB, and this one reads %d", mongoCollections, len(needs))
	}

	return needs, nil
}

// mongoFew is how many documents are enough for a question that only shows the first rows of a
// collection, or zero when it needs all of them.
func mongoFew(query string, args []any) int {
	tokens, err := sqltext.Dialects(MongoDB)[0].Tokens(query)
	if err != nil {
		return 0
	}
	if last := len(tokens) - 1; last >= 0 && tokens[last].Is(";") {
		tokens = tokens[:last]
	}
	n := len(tokens)
	if n < 6 || !tokens[0].Is("select") || !tokens[n-2].Is("limit") {
		return 0
	}
	froms := 0
	for i, token := range tokens[1 : n-2] {
		switch {
		case token.Is("from"):
			froms++
			// Of one table, and nothing after its name but another one.
			if rest := tokens[i+2 : n-2]; len(rest) != 1 && !(len(rest) == 3 && rest[1].Is("as")) {
				return 0
			}
		case token.Is("("), token.Is("distinct"):
			return 0
		}
	}
	if froms != 1 {
		return 0
	}
	limit := tokens[n-1].Text
	if limit == "?" && len(args) == 1 {
		limit = fmt.Sprint(args[0])
	}
	var few int
	if _, err := fmt.Sscanf(limit, "%d", &few); err != nil || few <= 0 || few > 10_000 {
		return 0
	}

	return few
}

// read gives the documents that are kept, or brings them. What is read for the first rows only
// is not kept for another question.
func (m *mongoDB) read(ctx context.Context, need mongoNeed, few int) (*mongoRows, error) {
	if few > 0 {
		rows := newMongoRows(need.columns)
		if err := m.bring(ctx, need, rows, few); err != nil {
			rows.leave()

			return nil, err
		}

		return rows, nil
	}
	for {
		rows := m.keep(need)
		rows.once.Do(func() {
			need.columns = rows.columns
			if rows.err = m.bring(ctx, need, rows, 0); rows.err != nil || mongoHeld.Load() > mongoHolds.idle {
				m.forget(need.from.name, rows)
			}
		})
		if rows.err == nil {
			return rows, nil
		}
		rows.leave()
		// Whoever began to bring them may have given up, and this one did not.
		if ctx.Err() != nil || !mongo.IsTimeout(rows.err) && !errors.Is(rows.err, context.Canceled) {
			return nil, rows.err
		}
	}
}

// keep finds the documents that somebody else asked for, or the place for them.
func (m *mongoDB) keep(need mongoNeed) *mongoRows {
	m.mu.Lock()
	defer m.mu.Unlock()
	name := need.from.name
	rows := m.kept[name]
	if rows == nil || !rows.has(need.columns) {
		columns := need.columns
		if rows != nil { // and the fields of who asked before
			columns = slices.Concat(columns, rows.columns)
			slices.Sort(columns)
			columns = slices.Compact(columns)
			rows.leave()
		}
		rows = newMongoRows(columns)
		m.kept[name] = rows
		time.AfterFunc(mongoKept, func() { m.forget(name, rows) })
	}
	rows.stay()

	return rows
}

func (m *mongoDB) forget(name string, rows *mongoRows) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.kept[name] == rows {
		delete(m.kept, name)
		rows.leave()
	}
}

func (m *mongoDB) bring(ctx context.Context, need mongoNeed, rows *mongoRows, few int) error {
	database, err := m.enter(ctx)
	if err != nil {
		return err
	}
	most := cmp.Or(few, m.settings.Documents, 200_000)
	columns := need.fields.named(need.columns)
	asked := options.Find().SetProjection(mongoPaths(columns)).SetLimit(int64(most) + 1)
	cursor, err := database.Collection(need.from.name).Find(ctx, bson.D{}, asked)
	if err != nil {
		return err
	}
	defer cursor.Close(context.WithoutCancel(ctx))

	return rows.fill(ctx, need.from.name, columns, func(add func([]any, int) error) error {
		cells := make([]any, len(columns))
		for read := 1; cursor.Next(ctx); read++ {
			if read > most {
				if few > 0 {
					return nil
				}

				return fmt.Errorf("%w: %q has more than %d", ErrTooManyDocuments, need.from.name, most)
			}
			size := 0
			for i, column := range columns {
				cells[i] = column.value(cursor.Current)
				text, _ := cells[i].(string)
				size += 8 + len(text)
			}
			if err := add(cells, size); err != nil {
				return err
			}
		}

		return cursor.Err()
	})
}
