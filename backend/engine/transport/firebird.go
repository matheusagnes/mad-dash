package transport

import (
	"errors"
	"net/url"
	"strings"

	"github.com/nakagami/firebirdsql"
)

func openFirebird(source Source, settings Settings) (engine, error) {
	// It is a path in the server or an alias of one, and after C: a colon is of another server.
	path := strings.TrimPrefix(source.Database, "/")
	if strings.Contains(path[min(2, len(path)):], ":") || strings.HasPrefix(path, "/") {
		return nil, &ConnectError{errors.New("the database is not a path in the server")}
	}
	address := url.URL{
		Scheme: "firebird", User: url.UserPassword(source.Username, source.Password), Host: source.address(3050), Path: "/" + path,
		RawQuery: url.Values{"charset": {"UTF8"}, "timezone": {"UTC"}, "role": {source.Role}}.Encode(),
	}
	connector, err := firebirdsql.NewConnector(address.String(), firebirdsql.WithDialer(firebirdsql.DialFunc(settings.Dial)))
	if err != nil {
		// The message of the driver may repeat the address, password included.
		return nil, errors.New("transport: the address of the Firebird server is not valid")
	}

	opened := openStandard(connector, settings, nil)
	opened.versionQuery = "SELECT rdb$get_context('SYSTEM', 'ENGINE_VERSION') FROM rdb$database"
	opened.kinds = map[string]string{
		"TEXT": "CHAR", "VARYING": "VARCHAR", "SHORT": "SMALLINT", "LONG": "INTEGER", "INT64": "BIGINT", "DOUBLE": "DOUBLE PRECISION",
		"TIMESTAMP WITH TIMEZONE": "TIMESTAMP WITH TIME ZONE", "TIME WITH TIMEZONE": "TIME WITH TIME ZONE",
	}
	if source.ReadOnly {
		opened.undo, opened.transaction.ReadOnly = true, true
	}

	return opened, nil
}
