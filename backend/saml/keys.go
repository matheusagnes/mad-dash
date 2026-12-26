package saml

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"math/big"
	"strings"
	"time"
)

// ParseCertificate reads PEM, or only what is inside of it, as metadata has it.
func ParseCertificate(text string) (*x509.Certificate, error) {
	for _, line := range []string{"-----BEGIN CERTIFICATE-----", "-----END CERTIFICATE-----"} {
		text = strings.ReplaceAll(text, line, "")
	}
	der, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(text), ""))
	if err != nil {
		return nil, err
	}
	certificate, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, err
	}
	if _, ok := certificate.PublicKey.(*rsa.PublicKey); !ok {
		return nil, errors.New("the certificate does not have an RSA key")
	}

	return certificate, nil
}

// NewKeys makes the key of this server and its certificate, both in PEM. The provider
// trusts the certificate because it was uploaded there, so it lasts long.
func NewKeys(host, organization string, now time.Time) (certificate, key string, err error) {
	private, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return "", "", err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 127))
	if err != nil {
		return "", "", err
	}
	short := func(text string) string { runes := []rune(text); return string(runes[:min(len(runes), 64)]) }
	template := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: short(host), Organization: []string{short(organization)}},
		NotBefore:    now.Add(-time.Minute),
		NotAfter:     now.AddDate(10, 0, 0),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &private.PublicKey, private)
	if err != nil {
		return "", "", err
	}
	secret, err := x509.MarshalPKCS8PrivateKey(private)
	if err != nil {
		return "", "", err
	}

	return armor("CERTIFICATE", der), armor("PRIVATE KEY", secret), nil
}

func armor(kind string, content []byte) string {
	return strings.TrimSpace(string(pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: content})))
}

func ParseKey(text string) (*rsa.PrivateKey, error) {
	block, _ := pem.Decode([]byte(text))
	if block == nil {
		return nil, errors.New("the key is not PEM")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, err
	}
	key, ok := parsed.(*rsa.PrivateKey)
	if !ok {
		return nil, errors.New("the key is not RSA")
	}

	return key, nil
}
