package transport

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"slices"
	"strings"

	"app/engine/failure"
)

// How the connection to PostgreSQL and MySQL is encrypted, from the weakest to the strongest,
// with the names of PostgreSQL.
const (
	Disable    = "disable"
	Prefer     = "prefer"      // when the server can, without checking who it is
	Require    = "require"     // always, without checking who it is
	VerifyCA   = "verify-ca"   // the authority has signed the certificate of the server
	VerifyFull = "verify-full" // and it is for the host that we asked for
)

// SSLModes are in the order of what they protect.
var SSLModes = []string{Disable, Prefer, Require, VerifyCA, VerifyFull}

// TLS is empty for Prefer and no certificates.
type TLS struct {
	Mode        string
	Authority   string // certificates (PEM) to trust instead of the ones of the system
	Certificate string // of the client (PEM), whose private key is in Source.Credentials
}

func (t TLS) mode() string {
	if t.Mode == "" {
		return Prefer
	}

	return t.Mode
}

// Verifies tells whether an authority is asked about the server.
func (t TLS) Verifies() bool { return t.mode() == VerifyCA || t.mode() == VerifyFull }

// WeakerThan tells whether somebody in between could read what before they could not.
func (t TLS) WeakerThan(before TLS) bool {
	return slices.Index(SSLModes, t.mode()) < slices.Index(SSLModes, before.mode()) ||
		before.Verifies() && t.Authority != before.Authority
}

// Encryption is how to encrypt a connection, or nil for not at all. Its errors are for
// whoever typed the certificates, and repeat nothing of them.
func (s Source) Encryption() (*tls.Config, error) {
	if strings.Contains(s.TLS.Authority+s.TLS.Certificate, "PRIVATE KEY") {
		// These two are shown to whoever may edit the source.
		return nil, badTLS("ssl_key_misplaced", "There is a private key where a certificate should be. It has a field of its own.")
	}
	configuration := &tls.Config{ServerName: s.Host, MinVersion: tls.VersionTLS12}
	switch s.TLS.mode() {
	case Disable:
		return nil, nil
	case Prefer, Require:
		configuration.InsecureSkipVerify = true
	case VerifyCA, VerifyFull:
		if s.TLS.Authority != "" {
			configuration.RootCAs = x509.NewCertPool()
			if !configuration.RootCAs.AppendCertsFromPEM([]byte(s.TLS.Authority)) {
				return nil, badTLS("ssl_ca", "The certificate of the authority is not a certificate in PEM format.")
			}
		}
		if s.TLS.mode() == VerifyCA {
			// The package only knows how to check the name too.
			configuration.InsecureSkipVerify = true
			configuration.VerifyConnection = signedBy(configuration.RootCAs)
		}
	default:
		return nil, badTLS("ssl_mode", "The SSL mode is not one of: disable, prefer, require, verify-ca, verify-full.")
	}

	if s.TLS.Certificate == "" {
		return configuration, nil
	}
	if s.Credentials == "" {
		return nil, badTLS("ssl_key_missing", "The certificate of the client needs its private key.")
	}
	if block, _ := pem.Decode([]byte(s.Credentials)); block != nil && (block.Type == "ENCRYPTED PRIVATE KEY" || block.Headers["DEK-Info"] != "") {
		return nil, badTLS("ssl_key_password", "The private key of the client has a password. Remove it from the key and try again.")
	}
	pair, err := tls.X509KeyPair([]byte(s.TLS.Certificate), []byte(s.Credentials))
	if err != nil {
		return nil, badTLS("ssl_pair", "The certificate of the client and its private key are not a pair in PEM format.")
	}
	configuration.Certificates = []tls.Certificate{pair}

	return configuration, nil
}

func badTLS(reason, message string) error {
	return failure.New(failure.InvalidDatasource, message, failure.Details("reason", reason))
}

func signedBy(authorities *x509.CertPool) func(tls.ConnectionState) error {
	return func(state tls.ConnectionState) error {
		options := x509.VerifyOptions{Roots: authorities, Intermediates: x509.NewCertPool()}
		for _, certificate := range state.PeerCertificates[1:] {
			options.Intermediates.AddCert(certificate)
		}
		if _, err := state.PeerCertificates[0].Verify(options); err != nil {
			return &tls.CertificateVerificationError{UnverifiedCertificates: state.PeerCertificates, Err: err}
		}

		return nil
	}
}
