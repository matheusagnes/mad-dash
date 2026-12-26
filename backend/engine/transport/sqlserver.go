package transport

import (
	"context"
	"net"
	"net/url"
	"strconv"

	mssql "github.com/microsoft/go-mssqldb"
)

func openSQLServer(source Source, settings Settings) (engine, error) {
	address := url.URL{
		Scheme: "sqlserver",
		Host:   source.address(1433),
		RawQuery: url.Values{
			"database":               {source.Database},
			"encrypt":                {strconv.FormatBool(!source.PlainText)},
			"TrustServerCertificate": {strconv.FormatBool(source.AnyCertificate)},
			"app name":               {"mad-dash"},
		}.Encode(),
	}
	var connector *mssql.Connector
	var err error
	if source.Identity != "" {
		connector, err = mssql.NewConnectorWithAccessTokenProvider(address.String(), func(ctx context.Context) (string, error) {
			token, _, err := settings.Enter(ctx, source)

			return token, err
		})
	} else {
		address.User = url.UserPassword(source.Username, source.Password)
		connector, err = mssql.NewConnector(address.String())
	}
	if err != nil {
		return nil, err
	}
	connector.Dialer = byName{settings.Dial, source.Host}

	opened := openStandard(connector, settings, nil)
	opened.versionQuery = "SELECT CAST(SERVERPROPERTY('ProductVersion') AS nvarchar(128))"
	opened.undo = source.ReadOnly
	opened.value = func(kind string, value any) any {
		if raw, ok := value.([]byte); ok && kind == "UNIQUEIDENTIFIER" {
			var id mssql.UniqueIdentifier
			if id.Scan(raw) == nil {
				return id.String()
			}
		}

		return plain(kind, value)
	}

	return opened, nil
}

// byName hands the name of the server to who dials, instead of resolving it here.
type byName struct {
	dial DialFunc
	host string
}

func (d byName) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	return d.dial(ctx, network, address)
}

func (d byName) HostName() string { return d.host }
