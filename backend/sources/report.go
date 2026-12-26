package sources

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/engine/failure"
	"app/engine/transport"
	"app/models"
)

// Report is what happened when trying to enter a source, step by step.
type Report struct {
	OK        bool    `json:"ok"`
	Version   *string `json:"version"`
	LatencyMS *int64  `json:"latencyMs"`
	Steps     []Step  `json:"steps"`
}

type Step struct {
	Step    string           `json:"step"` // dns, tcp, connect or query
	OK      bool             `json:"ok"`
	MS      int64            `json:"ms"`
	Message string           `json:"message,omitzero"`
	Code    string           `json:"code,omitzero"`
	Reason  transport.Reason `json:"reason,omitzero"`
	// DriverMessage is for administrators.
	DriverMessage string `json:"driverMessage,omitzero"`
}

// What to do about each reason. The studio has them in other languages.
var advice = map[transport.Reason]string{
	transport.AuthFailed:        "Authentication failed — the server rejected the credentials.",
	transport.TLSFailed:         "TLS handshake failed — check the certificate and the SSL mode.",
	transport.TLSUnsupported:    "The server does not accept encrypted connections. Turn SSL on there, or choose another SSL mode.",
	transport.Untrusted:         "The certificate of the server was not signed by an authority that this connection trusts, or it has expired. Check the certificate of the authority.",
	transport.OtherHost:         "The certificate of the server is for another host name. Check the host, or verify only the authority.",
	transport.HostUnresolved:    "The host name could not be resolved.",
	transport.ConnectionRefused: "The connection was refused — check the port and that the server accepts remote clients.",
	transport.ConnectTimedOut:   "The connection timed out — check the network route and any firewall in between.",
	transport.UnknownDatabase:   "Connected, but the database or schema does not exist for this user.",
	transport.PermissionDenied:  "Connected, but this user is not allowed to run the query.",
}

// Test enters a source and stops at the first step that fails, which is the one to fix. It
// reads nothing of the customer, so the rules on rows have no part in it.
func (d *Databases) Test(ctx context.Context, source *models.DataSource) (*Report, error) {
	report := d.probe(ctx, source, func(run models.QueryRun, err error) { d.record(ctx, source, run, Origin{Name: "test"}, err) })

	return report, d.keep(ctx, source, report)
}

// Try is the same for a source that is not stored yet, and stores nothing.
func (d *Databases) Try(ctx context.Context, source *models.DataSource) *Report {
	return d.probe(ctx, source, func(models.QueryRun, error) {})
}

func (d *Databases) probe(ctx context.Context, source *models.DataSource, record func(models.QueryRun, error)) *Report {
	report := &Report{Steps: []Step{}}
	to, err := d.connection(ctx, source)
	try := func(name string, work func() (string, error)) bool {
		started := time.Now()
		message, err := work()
		step := Step{Step: name, OK: err == nil, Message: message, MS: time.Since(started).Milliseconds()}
		if err != nil {
			step = d.failed(ctx, step, err)
			step.DriverMessage = withoutSecrets(step.DriverMessage, to)
		}
		report.Steps = append(report.Steps, step)

		return err == nil
	}

	if err == nil {
		// The first two steps would tell what is in the network of the product.
		err = d.allow(ctx, to)
	}
	if err != nil {
		try("connect", func() (string, error) { return "", err })

		return report
	}

	report.OK = d.reach(ctx, to.Address(), try) &&
		try("connect", func() (string, error) {
			status, err := d.pools.Ping(ctx, to)
			run := models.QueryRun{SQL: "(ping)"}
			if err == nil {
				report.Version, report.LatencyMS = &status.Version, new(status.Took.Milliseconds())
				run.ExecMS = report.LatencyMS
			}
			record(run, err)
			if err != nil {
				return "", err
			}

			return "Connected · " + status.Version, nil
		}) &&
		try("query", func() (string, error) {
			_, run, err := d.execute(ctx, source, "SELECT 1", nil)
			if run.SQL != "" {
				record(run, err)
			}

			return "", err
		})

	return report
}

// withoutSecrets is for the drivers that repeat what they were given.
func withoutSecrets(message string, to transport.Source) string {
	secrets := []string{to.Password, to.Credentials}
	if to.SSH != nil {
		secrets = append(secrets, to.SSH.Password, to.SSH.PrivateKey)
	}
	for _, secret := range secrets {
		if secret != "" {
			message = strings.ReplaceAll(message, secret, "***")
			message = strings.ReplaceAll(message, url.QueryEscape(secret), "***")
		}
	}

	return message
}

// reach finds the server and its port. A file needs neither.
func (d *Databases) reach(ctx context.Context, address string, try func(string, func() (string, error)) bool) bool {
	if address == "" {
		return true
	}
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return true // entering will tell better
	}
	ctx, cancel := context.WithTimeout(ctx, d.settings.Connect)
	defer cancel()

	return try("dns", func() (string, error) {
		if _, err := netip.ParseAddr(host); err == nil {
			return "IP " + host, nil
		}
		ips, err := net.DefaultResolver.LookupHost(ctx, host)
		if err != nil {
			return "", &transport.ConnectError{Err: err}
		}

		return host + " → " + ips[0], nil
	}) && try("tcp", func() (string, error) {
		connection, err := d.guard.DialContext(ctx, "tcp", address)
		if err != nil {
			return "", &transport.ConnectError{Err: err}
		}
		connection.Close()

		return "Port " + port + " open", nil
	})
}

func (d *Databases) failed(ctx context.Context, step Step, err error) Step {
	explained := d.explain(ctx, err)
	step.Code, step.Message = api.InternalUnexpected, "An unexpected error occurred."
	if known, ok := errors.AsType[*api.Error](explained); ok {
		step.Code, step.Message = known.Code, known.Message
	} else if refused, ok := errors.AsType[*failure.Error](explained); ok {
		step.Code, step.Message = refused.Code, refused.Message
	}
	if reason := transport.ReasonOf(err); advice[reason] != "" {
		step.Reason, step.Message = reason, advice[reason]
	}
	if d.MayReadErrors(ctx) {
		step.DriverMessage = err.Error()
	}

	return step
}

func (d *Databases) keep(ctx context.Context, source *models.DataSource, report *Report) error {
	status := "offline"
	if report.OK {
		status = "online"
	}

	return model.Update(ctx, source, db.Values{
		"status": status, "server_version": report.Version, "last_checked_at": date.Now(ctx),
	})
}
