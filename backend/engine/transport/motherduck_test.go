package transport

import (
	"crypto/tls"
	"encoding/csv"
	"net"
	"os"
	"os/exec"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgproto3"
	"github.com/jackc/pgx/v5/pgtype"
)

// duck is the endpoint of MotherDuck as its documentation has it: the protocol of PostgreSQL,
// always encrypted, that refuses the settings of a PostgreSQL.
type duck struct {
	mu      sync.Mutex
	startup map[string]string
	token   string
	sent    []string
	types   [][]uint32
}

func (d *duck) serve(t *testing.T) Source {
	t.Helper()
	by := authority(t)
	certificate, err := tls.X509KeyPair(pair(by.sign("localhost", time.Now().Add(time.Hour))))
	if err != nil {
		t.Fatal(err)
	}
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
			go d.talk(connection, &tls.Config{Certificates: []tls.Certificate{certificate}})
		}
	}()

	return Source{
		Engine: MotherDuck, Host: "localhost", Port: listener.Addr().(*net.TCPAddr).Port, Database: "sales", Password: "a-token",
		TLS: TLS{Authority: by.pem}, ReadOnly: true,
	}
}

func unzipped(certificate, key string) ([]byte, []byte) { return []byte(certificate), []byte(key) }

func (d *duck) talk(plain net.Conn, encryption *tls.Config) {
	defer plain.Close()
	if _, err := pgproto3.NewBackend(plain, plain).ReceiveStartupMessage(); err != nil {
		return
	}
	plain.Write([]byte("S"))
	connection := tls.Server(plain, encryption)
	backend := pgproto3.NewBackend(connection, connection)
	first, err := backend.ReceiveStartupMessage()
	if err != nil {
		return
	}
	backend.Send(&pgproto3.AuthenticationCleartextPassword{})
	backend.Flush()
	backend.SetAuthType(pgproto3.AuthTypeCleartextPassword)
	password, err := backend.Receive()
	if err != nil {
		return
	}
	d.mu.Lock()
	d.startup, d.token = first.(*pgproto3.StartupMessage).Parameters, password.(*pgproto3.PasswordMessage).Password
	d.mu.Unlock()
	ready := &pgproto3.ReadyForQuery{TxStatus: 'I'}
	backend.Send(&pgproto3.AuthenticationOk{})
	backend.Send(ready)
	backend.Flush()

	query, failed := "", false
	for {
		message, err := backend.Receive()
		if err != nil {
			return
		}
		switch message := message.(type) {
		case *pgproto3.Sync:
			failed = false
			backend.Send(ready)
			backend.Flush()
		case *pgproto3.Query:
			backend.Send(&pgproto3.CommandComplete{CommandTag: []byte("OK")})
			backend.Send(ready)
			backend.Flush()
		case *pgproto3.Terminate:
			return
		case *pgproto3.Parse:
			query = message.Query
			d.mu.Lock()
			d.sent, d.types = append(d.sent, query), append(d.types, slices.Clone(message.ParameterOIDs))
			d.mu.Unlock()
			if strings.HasPrefix(query, "SET") {
				failed = true
				backend.Send(&pgproto3.ErrorResponse{Severity: "ERROR", Code: "XX000", Message: "Permission Error: SET is not allowed"})
			}
			if strings.Contains(query, "totl") {
				failed = true
				backend.Send(&pgproto3.ErrorResponse{Severity: "ERROR", Code: "XX000", Message: `Binder Error: Referenced column "totl" not found`})
			}
		case *pgproto3.Describe:
			if failed || !strings.HasPrefix(query, "SELECT") {
				continue
			}
			backend.Send(&pgproto3.RowDescription{Fields: []pgproto3.FieldDescription{
				{Name: []byte("n"), DataTypeOID: pgtype.Int8OID}, {Name: []byte("t"), DataTypeOID: pgtype.TextOID},
			}})
		case *pgproto3.Execute:
			if failed {
				continue
			}
			if strings.HasPrefix(query, "SELECT") {
				backend.Send(&pgproto3.DataRow{Values: [][]byte{[]byte("7"), []byte("v1.4.1")}})
			}
			backend.Send(&pgproto3.CommandComplete{CommandTag: []byte("OK")})
		}
	}
}

func TestMotherDuckIsADuckThatSpeaksPostgreSQL(t *testing.T) {
	server := &duck{}
	source := server.serve(t)
	pools := open(t, quick)
	result := run(t, pools, source, "SELECT n, t FROM x WHERE a = $1 AND b = $2 AND c = $3 AND d > $4", int64(1), "two", 1.5, true)
	if !reflect.DeepEqual(result.Rows, [][]any{{int64(7), "v1.4.1"}}) {
		t.Errorf("%v", result.Rows)
	}
	if server.token != "a-token" || server.startup["user"] != "postgres" || server.startup["database"] != "sales" || server.startup["options"] != "--attach_mode=single" {
		t.Errorf("%q, %v", server.token, server.startup)
	}
	if len(server.sent) != 3 || server.sent[0] != "BEGIN" || server.sent[2] != "ROLLBACK" {
		t.Errorf("what a query writes has to be undone, and no setting is taken: %q", server.sent)
	}
	if want := []uint32{pgtype.Int8OID, pgtype.TextOID, pgtype.Float8OID, pgtype.BoolOID}; !slices.Equal(server.types[1], want) {
		t.Errorf("got %v, want %v", server.types[1], want)
	}
	if _, err := pools.Run(t.Context(), source, "SELECT totl FROM x"); ReasonOf(err) != UnknownColumn {
		t.Errorf("%v", err)
	}

	source.TLS.Authority = ""
	if _, err := open(t, quick).Ping(t.Context(), source); ReasonOf(err) != Untrusted {
		t.Errorf("the token went to a server that nobody knows: %v", err)
	}
}

// The program of DuckDB has the same names in it as MotherDuck, where nobody can try them without
// an account.
func TestTheNamesOfADuckDB(t *testing.T) {
	program := os.Getenv("MD_TEST_DUCKDB")
	if program == "" {
		t.Skip("needs MD_TEST_DUCKDB, the path of its program")
	}
	questions := catalogs[MotherDuck]
	made := `CREATE TABLE shops (id INTEGER PRIMARY KEY, name VARCHAR NOT NULL);
		CREATE TABLE "my orders" (id INTEGER, shop INTEGER REFERENCES shops (id), total DECIMAL(10, 2), moment TIMESTAMP WITH TIME ZONE);
		INSERT INTO shops VALUES (1, 'a'), (2, 'b');
		CREATE VIEW big AS SELECT * FROM "my orders" WHERE total > 10;`
	for _, c := range []struct {
		question string
		want     [][]string
	}{
		{questions.tables, [][]string{{"big", "true", ""}, {"my orders", "false", ""}, {"shops", "false", ""}}},
		{questions.columns, [][]string{
			{"big", "id", "INTEGER", "true"}, {"big", "shop", "INTEGER", "true"}, {"big", "total", "DECIMAL(10,2)", "true"}, {"big", "moment", "TIMESTAMP WITH TIME ZONE", "true"},
			{"my orders", "id", "INTEGER", "true"}, {"my orders", "shop", "INTEGER", "true"}, {"my orders", "total", "DECIMAL(10,2)", "true"},
			{"my orders", "moment", "TIMESTAMP WITH TIME ZONE", "true"}, {"shops", "id", "INTEGER", "false"}, {"shops", "name", "VARCHAR", "false"},
		}},
		{questions.primary, [][]string{{"shops", "id"}}},
		{questions.foreign, [][]string{{"my orders", "shop", "shops", "id"}}},
		{questions.rows + " AND estimated_size > 0", [][]string{{"shops", "2"}}},
	} {
		output, err := exec.Command(program, "-csv", "-noheader", "-nullvalue", "", "-c", made+c.question).Output()
		if err != nil {
			t.Fatalf("%v\n%s", err, c.question)
		}
		if got, err := csv.NewReader(strings.NewReader(string(output))).ReadAll(); err != nil || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s\ngot  %q\nwant %q, %v", c.question, got, c.want, err)
		}
	}
}
