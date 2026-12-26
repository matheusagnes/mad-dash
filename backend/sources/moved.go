package sources

import (
	"cmp"

	"app/engine/transport"
	"app/models"
)

// Moved says if a source would send its password to another server than before, or by a
// way where others can read it, and if its tunnel begins somewhere else.
func Moved(before, after *models.DataSource) (server, tunnel bool) {
	from, to := address(before), address(after)
	tunnel = text(before.SSHHost) != text(after.SSHHost) ||
		cmp.Or(number(before.SSHPort), 22) != cmp.Or(number(after.SSHPort), 22)
	server = from.Engine != to.Engine || from.Host != to.Host || port(from) != port(to) ||
		from.PlainText != to.PlainText || from.AnyCertificate != to.AnyCertificate || to.TLS.WeakerThan(from.TLS) ||
		(from.SSH == nil) != (to.SSH == nil) || to.SSH != nil && tunnel

	return server, tunnel
}

func port(source transport.Source) int {
	if source.Port != 0 {
		return source.Port
	}
	if source.Engine == transport.ClickHouse && source.PlainText {
		return 8123
	}

	return map[string]int{transport.Postgres: 5432, transport.MySQL: 3306, transport.SQLServer: 1433, transport.ClickHouse: 8443}[source.Engine]
}
