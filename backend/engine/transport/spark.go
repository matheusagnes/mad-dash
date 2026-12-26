package transport

import (
	"cmp"
	"context"
	"crypto/tls"
	"database/sql/driver"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/apache/thrift/lib/go/thrift"
	"github.com/beltran/gohive/hiveserver"

	"app/engine/guard"
	"app/engine/sqltext"
)

// Spark is asked by the protocol of the second server of Hive, which its Thrift server speaks.
// Of the client of Hive only the messages are used, made from the definition of the protocol.
type spark struct{ *standard }

func openSpark(source Source, settings Settings) (engine, error) {
	open := openStandard(&sparkConnector{source, settings}, settings, nil)
	open.versionQuery = "SELECT version()"
	if source.ReadOnly {
		open.accept = func(query string) (string, error) {
			// It has no session that only reads.
			return query, guard.Validate(strings.TrimPrefix(query, "EXPLAIN "), Spark)
		}
	}

	return &spark{open}, nil
}

// version leaves out the commit that comes after the number.
func (s *spark) version(ctx context.Context) (string, error) {
	version, err := s.standard.version(ctx)
	number, _, _ := strings.Cut(version, " ")

	return number, err
}

// names asks for the tables and columns with the messages that the protocol has for it: there
// is no catalog to read them from in a query.
func (s *spark) names(ctx context.Context, source Source) (tables, columns *Result, err error) {
	limited, cancel := context.WithTimeout(ctx, s.statement)
	defer cancel()
	connection, err := s.db.Conn(limited)
	if err != nil {
		return nil, nil, err
	}
	defer connection.Close()
	// An underscore is any letter in what is asked for.
	schema := hiveserver.TPatternOrIdentifier(strings.NewReplacer(`_`, `\_`, `%`, `\%`).Replace(source.sparkDatabase()))
	err = connection.Raw(func(raw any) error {
		c := raw.(*sparkConn)
		found, err := c.ask(limited, func() (*hiveserver.TStatus, *hiveserver.TOperationHandle, error) {
			answer, err := c.client.GetTables(limited, &hiveserver.TGetTablesReq{SessionHandle: c.session, SchemaName: &schema})

			return answer.GetStatus(), answer.GetOperationHandle(), err
		}, "TABLE_NAME", "TABLE_TYPE")
		if err != nil {
			return err
		}
		tables = &Result{}
		for _, row := range found {
			tables.Rows = append(tables.Rows, []any{row[0], strings.Contains(name(row[1]), "VIEW"), nil})
		}
		found, err = c.ask(limited, func() (*hiveserver.TStatus, *hiveserver.TOperationHandle, error) {
			answer, err := c.client.GetColumns(limited, &hiveserver.TGetColumnsReq{SessionHandle: c.session, SchemaName: &schema})

			return answer.GetStatus(), answer.GetOperationHandle(), err
		}, "TABLE_NAME", "COLUMN_NAME", "TYPE_NAME", "NULLABLE")
		columns = &Result{Rows: found}

		return err
	})
	if err != nil && ctx.Err() == nil && limited.Err() != nil {
		err = fmt.Errorf("%w: %w", ErrTimeout, err)
	}

	return tables, columns, err
}

// ask takes some columns of what a question of the catalog answers.
func (c *sparkConn) ask(ctx context.Context, send func() (*hiveserver.TStatus, *hiveserver.TOperationHandle, error), wanted ...string) ([][]any, error) {
	rows := &sparkRows{connection: c, ctx: ctx}
	err := c.call(ctx, func() error {
		status, operation, err := send()
		if err == nil {
			err = sparkFailure(status)
		}
		rows.operation = operation

		return err
	})
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	if err := rows.describe(); err != nil {
		return nil, err
	}
	places := make([]int, len(wanted))
	for i, name := range wanted {
		if places[i] = slices.Index(rows.names, name); places[i] < 0 {
			return nil, fmt.Errorf("transport: Spark did not say the %s", name)
		}
	}
	var all [][]any
	row := make([]driver.Value, len(rows.names))
	for {
		if err := rows.Next(row); err == io.EOF {
			return all, nil
		} else if err != nil {
			return nil, err
		}
		cells := make([]any, len(wanted))
		for i, place := range places {
			cells[i] = row[place]
		}
		all = append(all, cells)
	}
}

func (s Source) sparkDatabase() string { return strings.ToLower(cmp.Or(s.Database, "default")) }

type sparkConnector struct {
	source   Source
	settings Settings
}

func (c *sparkConnector) Driver() driver.Driver { return nil }

func (c *sparkConnector) Connect(ctx context.Context) (driver.Conn, error) {
	connection, err := c.reach(ctx)
	if err != nil {
		return nil, err
	}
	if err := connection.enter(ctx); err != nil {
		connection.network.Close()

		return nil, err
	}

	return connection, nil
}

// reach is a connection without a session.
func (c *sparkConnector) reach(ctx context.Context) (*sparkConn, error) {
	network, err := c.settings.Dial(ctx, "tcp", c.source.address(Ports[Spark]))
	if err != nil {
		return nil, err
	}
	defer context.AfterFunc(ctx, func() { network.Close() })()
	if !c.source.PlainText {
		config := &tls.Config{}
		if c.settings.certificates != nil {
			config = c.settings.certificates.Clone()
		}
		config.ServerName = c.source.Host
		secure := tls.Client(network, config)
		if err := secure.HandshakeContext(ctx); err != nil {
			network.Close()

			return nil, err
		}
		network = secure
	}
	if err := saslPlain(network, cmp.Or(c.source.Username, "anonymous"), cmp.Or(c.source.Password, "x")); err != nil {
		network.Close()

		return nil, err
	}
	most := int32(256 << 20)
	config := &thrift.TConfiguration{MaxMessageSize: most, MaxFrameSize: most}
	framed := thrift.NewTFramedTransportConf(thrift.NewTSocketFromConnConf(network, config), config)
	protocol := thrift.NewTBinaryProtocolConf(framed, config)

	return &sparkConn{from: c, network: network, client: hiveserver.NewTCLIServiceClient(thrift.NewTStandardClient(protocol, protocol))}, nil
}

func (c *sparkConn) enter(ctx context.Context) error {
	open := hiveserver.NewTOpenSessionReq()
	open.ClientProtocol = hiveserver.TProtocolVersion_HIVE_CLI_SERVICE_PROTOCOL_V8
	open.Configuration = map[string]string{"use:database": c.from.source.sparkDatabase()}
	answer, err := c.client.OpenSession(ctx, open)
	if err != nil {
		return err
	}
	if err := sparkFailure(answer.GetStatus()); err != nil {
		return err
	}
	c.session = answer.GetSessionHandle()
	// What a person writes as ${...} is text, and a name such as csv.`file` is only of a table.
	for _, setting := range []string{"SET spark.sql.session.timeZone=UTC", "SET spark.sql.variable.substitute=false", "SET spark.sql.runSQLOnFiles=false"} {
		if err := c.set(ctx, setting); err != nil {
			return err
		}
	}

	return nil
}

// saslPlain enters with a name and a password. Every message has a letter of what it is, and
// its length; after it, each message has the length only.
func saslPlain(network io.ReadWriter, username, password string) error {
	const start, ok, complete = 1, 2, 5
	if strings.ContainsRune(username+password, 0) {
		return errors.New("a zero cannot be in the name nor in the password")
	}
	write := func(status byte, text string) []byte {
		return append(binary.BigEndian.AppendUint32([]byte{status}, uint32(len(text))), text...)
	}
	message := append(write(start, "PLAIN"), write(ok, "\x00"+username+"\x00"+password)...)
	if _, err := network.Write(message); err != nil {
		return err
	}
	head := make([]byte, 5)
	if _, err := io.ReadFull(network, head); err != nil {
		return err
	}
	size := binary.BigEndian.Uint32(head[1:])
	if size > 64<<10 {
		return errors.New("this is not a Thrift server of Spark")
	}
	text := make([]byte, size)
	if _, err := io.ReadFull(network, text); err != nil {
		return err
	}
	if head[0] != complete {
		return &ServerError{Spark, 0, "401", string(text)}
	}

	return nil
}

type sparkConn struct {
	from    *sparkConnector
	network net.Conn
	client  *hiveserver.TCLIServiceClient
	session *hiveserver.TSessionHandle
	broken  bool
}

func (c *sparkConn) Prepare(string) (driver.Stmt, error)      { return nil, errors.ErrUnsupported }
func (c *sparkConn) Begin() (driver.Tx, error)                { return nil, errors.ErrUnsupported }
func (c *sparkConn) IsValid() bool                            { return !c.broken }
func (c *sparkConn) CheckNamedValue(*driver.NamedValue) error { return nil }

func (c *sparkConn) Close() error {
	if !c.broken {
		c.within(5*time.Second, func(ctx context.Context) error {
			_, err := c.client.CloseSession(ctx, &hiveserver.TCloseSessionReq{SessionHandle: c.session})

			return err
		})
	}

	return c.network.Close()
}

// abandon stops what the server does for a connection that was cut. It says whether a query has
// ended only when it has, or some seconds later, so the time of a query usually ends in between.
// Closing a session stops its queries, and another connection may close it.
func (c *sparkConn) abandon() {
	if c.session == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	other, err := c.from.reach(ctx)
	if err != nil {
		return
	}
	defer other.network.Close()
	other.call(ctx, func() error {
		_, err := other.client.CloseSession(ctx, &hiveserver.TCloseSessionReq{SessionHandle: c.session})

		return err
	})
}

// within gives a time to what is done when nobody waits any longer.
func (c *sparkConn) within(limit time.Duration, work func(context.Context) error) {
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	c.call(ctx, func() error { return work(ctx) })
}

// call ends with its context, which the client of Thrift does not look at while it reads. The
// connection is then of no use.
func (c *sparkConn) call(ctx context.Context, work func() error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	stop := context.AfterFunc(ctx, func() { c.network.Close() })
	err := work()
	if !stop() {
		c.broken = true
		c.abandon()

		return ctx.Err()
	}
	if _, ok := errors.AsType[thrift.TTransportException](err); ok {
		c.broken = true

		return errors.Join(driver.ErrBadConn, err)
	}

	return err
}

func (c *sparkConn) set(ctx context.Context, statement string) error {
	rows, err := c.QueryContext(ctx, statement, nil)
	if err != nil {
		return err
	}

	return rows.Close()
}

func (c *sparkConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	query, err := sparkValues(query, args)
	if err != nil {
		return nil, err
	}
	ask := hiveserver.NewTExecuteStatementReq()
	ask.SessionHandle, ask.Statement, ask.RunAsync = c.session, query, true
	var answer *hiveserver.TExecuteStatementResp
	if err := c.call(ctx, func() (err error) { answer, err = c.client.ExecuteStatement(ctx, ask); return err }); err != nil {
		return nil, err
	}
	if err := sparkFailure(answer.GetStatus()); err != nil {
		return nil, err
	}
	rows := &sparkRows{connection: c, ctx: ctx, operation: answer.GetOperationHandle()}
	if err := rows.wait(); err != nil {
		if ctx.Err() != nil && !c.broken {
			c.within(5*time.Second, func(ctx context.Context) error {
				_, err := c.client.CancelOperation(ctx, &hiveserver.TCancelOperationReq{OperationHandle: rows.operation})

				return err
			})
		}
		rows.Close()

		return nil, err
	}

	return rows, nil
}

type sparkRows struct {
	connection *sparkConn
	ctx        context.Context
	operation  *hiveserver.TOperationHandle
	names      []string
	kinds      []string
	page       []*hiveserver.TColumn
	size, next int
}

func (r *sparkRows) wait() error {
	client := r.connection.client
	for wait := 20 * time.Millisecond; ; wait = min(2*wait, time.Second) {
		var answer *hiveserver.TGetOperationStatusResp
		err := r.connection.call(r.ctx, func() (err error) {
			answer, err = client.GetOperationStatus(r.ctx, &hiveserver.TGetOperationStatusReq{OperationHandle: r.operation})

			return err
		})
		if err != nil {
			return err
		}
		if err := sparkFailure(answer.GetStatus()); err != nil {
			return err
		}
		switch answer.GetOperationState() {
		case hiveserver.TOperationState_FINISHED_STATE:
			return r.describe()
		case hiveserver.TOperationState_INITIALIZED_STATE, hiveserver.TOperationState_PENDING_STATE, hiveserver.TOperationState_RUNNING_STATE:
		default:
			return sparkError(answer.GetErrorMessage(), answer.GetOperationState().String())
		}
		select {
		case <-r.ctx.Done():
			return r.ctx.Err()
		case <-time.After(wait):
		}
	}
}

func (r *sparkRows) describe() error {
	var answer *hiveserver.TGetResultSetMetadataResp
	err := r.connection.call(r.ctx, func() (err error) {
		answer, err = r.connection.client.GetResultSetMetadata(r.ctx, &hiveserver.TGetResultSetMetadataReq{OperationHandle: r.operation})

		return err
	})
	if err != nil {
		return err
	}
	if err := sparkFailure(answer.GetStatus()); err != nil {
		return err
	}
	for _, column := range answer.GetSchema().GetColumns() {
		kind := ""
		if types := column.GetTypeDesc().GetTypes(); len(types) > 0 && types[0].PrimitiveEntry != nil {
			entry := types[0].PrimitiveEntry
			kind = strings.TrimSuffix(entry.Type.String(), "_TYPE")
			var facts map[string]*hiveserver.TTypeQualifierValue
			if entry.TypeQualifiers != nil {
				facts = entry.TypeQualifiers.Qualifiers
			}
			if kind == "DECIMAL" && facts["precision"] != nil && facts["scale"] != nil {
				kind = fmt.Sprintf("DECIMAL(%d,%d)", facts["precision"].GetI32Value(), facts["scale"].GetI32Value())
			}
		}
		r.names, r.kinds = append(r.names, column.GetColumnName()), append(r.kinds, kind)
	}

	return nil
}

func (r *sparkRows) Columns() []string                       { return r.names }
func (r *sparkRows) ColumnTypeDatabaseTypeName(i int) string { return r.kinds[i] }

func (r *sparkRows) Close() error {
	if r.connection.broken {
		return nil
	}
	r.connection.within(5*time.Second, func(ctx context.Context) error {
		_, err := r.connection.client.CloseOperation(ctx, &hiveserver.TCloseOperationReq{OperationHandle: r.operation})

		return err
	})

	return nil
}

func (r *sparkRows) Next(row []driver.Value) error {
	if r.next == r.size {
		var answer *hiveserver.TFetchResultsResp
		err := r.connection.call(r.ctx, func() (err error) {
			answer, err = r.connection.client.FetchResults(r.ctx, &hiveserver.TFetchResultsReq{
				OperationHandle: r.operation, Orientation: hiveserver.TFetchOrientation_FETCH_NEXT, MaxRows: 1000,
			})

			return err
		})
		if err != nil {
			return err
		}
		if err := sparkFailure(answer.GetStatus()); err != nil {
			return err
		}
		r.page, r.next = answer.GetResults().GetColumns(), 0
		// What says whether there are more rows is never right.
		if r.size = 0; len(r.page) > 0 {
			_, r.size, _ = sparkCell(r.page[0], 0)
		}
		if r.size == 0 {
			return io.EOF
		}
	}
	for i := range row {
		row[i] = nil
		if i >= len(r.page) {
			continue
		}
		value, _, null := sparkCell(r.page[i], r.next)
		if !null {
			row[i] = value
		}
	}
	r.next++

	return nil
}

// sparkCell gives a value of a column, how many it has, and whether that one is null.
func sparkCell(column *hiveserver.TColumn, at int) (value any, size int, null bool) {
	switch {
	case column.BoolVal != nil:
		return cellOf(column.BoolVal.Values, column.BoolVal.Nulls, at, func(v bool) any { return v })
	case column.ByteVal != nil:
		return cellOf(column.ByteVal.Values, column.ByteVal.Nulls, at, func(v int8) any { return int64(v) })
	case column.I16Val != nil:
		return cellOf(column.I16Val.Values, column.I16Val.Nulls, at, func(v int16) any { return int64(v) })
	case column.I32Val != nil:
		return cellOf(column.I32Val.Values, column.I32Val.Nulls, at, func(v int32) any { return int64(v) })
	case column.I64Val != nil:
		return cellOf(column.I64Val.Values, column.I64Val.Nulls, at, func(v int64) any { return v })
	case column.DoubleVal != nil:
		return cellOf(column.DoubleVal.Values, column.DoubleVal.Nulls, at, func(v float64) any { return v })
	case column.StringVal != nil:
		return cellOf(column.StringVal.Values, column.StringVal.Nulls, at, func(v string) any { return v })
	case column.BinaryVal != nil:
		return cellOf(column.BinaryVal.Values, column.BinaryVal.Nulls, at, func(v []byte) any { return v })
	}

	return nil, 0, true
}

func cellOf[T any](values []T, nulls []byte, at int, read func(T) any) (value any, size int, null bool) {
	if at >= len(values) {
		return nil, len(values), true
	}

	return read(values[at]), len(values), at/8 < len(nulls) && nulls[at/8]&(1<<(at%8)) != 0
}

// sparkClass is the name that Spark has for a mistake: "[UNRESOLVED_COLUMN.WITH_SUGGESTION] ...".
var sparkClass = regexp.MustCompile(`\[([A-Z][A-Z0-9_]+)(\.[A-Z0-9_]+)*\] `)

// sparkError leaves out the names of the classes of Java around what went wrong.
func sparkError(message, fallback string) error {
	code := fallback
	if classes := sparkClass.FindAllStringSubmatchIndex(message, -1); classes != nil {
		first, last := classes[0], classes[len(classes)-1]
		code, message = message[first[2]:first[3]], message[last[1]:]
	}
	message, _, _ = strings.Cut(message, "\n\tat ")

	return &ServerError{Spark, 0, code, cmp.Or(strings.TrimSpace(message), fallback)}
}

func sparkFailure(status *hiveserver.TStatus) error {
	switch status.GetStatusCode() {
	case hiveserver.TStatusCode_SUCCESS_STATUS, hiveserver.TStatusCode_SUCCESS_WITH_INFO_STATUS, hiveserver.TStatusCode_STILL_EXECUTING_STATUS:
		return nil
	}

	return sparkError(status.GetErrorMessage(), status.GetStatusCode().String())
}

var (
	sparkMark = regexp.MustCompile(`:md_p([0-9]+)\b`)
	// sparkPlain has nothing with a meaning inside of quotes, in any of the settings.
	sparkPlain = regexp.MustCompile(`^[\pL\pN _.,:/@+-]*$`)
)

// sparkText writes a text. One with anything else than letters and digits goes as the bytes that
// it is made of, so that no setting about quotes and backslashes can take it for code.
func sparkText(text string) string {
	if sparkPlain.MatchString(text) {
		return "'" + text + "'"
	}

	return "cast(X'" + hex.EncodeToString([]byte(text)) + "' AS STRING)"
}

// sparkValues writes the values in the query, because the protocol has no place for them.
func sparkValues(query string, args []driver.NamedValue) (string, error) {
	if len(args) == 0 {
		return query, nil
	}
	values := make([]string, len(args))
	for i, arg := range args {
		written, err := text(arg.Value)
		if err != nil {
			return "", fmt.Errorf("parameter %d: %w", i+1, err)
		}
		values[i] = string(written)
		if strings.HasPrefix(values[i], "-") {
			values[i] = "(" + values[i] + ")" // after another minus it would begin a comment
		}
		switch value := arg.Value.(type) {
		case nil:
			values[i] = "NULL"
		case string:
			values[i] = sparkText(value)
		case float64:
			values[i] = "cast('" + string(written) + "' AS DOUBLE)"
		}
	}
	pieces, err := sqltext.Split(query, Spark)
	if err != nil {
		return "", err
	}
	var out strings.Builder
	for _, piece := range pieces {
		if piece.Kind == sqltext.Code {
			piece.Text = sparkMark.ReplaceAllStringFunc(piece.Text, func(mark string) string {
				if n, err := strconv.Atoi(mark[len(":md_p"):]); err == nil && n >= 1 && n <= len(values) {
					return values[n-1]
				}

				return mark
			})
		}
		out.WriteString(piece.Text)
	}

	return out.String(), nil
}
