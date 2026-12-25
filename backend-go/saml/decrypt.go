package saml

import (
	"crypto"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/rsa"
	_ "crypto/sha1" // The usual hash of OAEP, where it only spreads bits.
	_ "crypto/sha256"
	"encoding/base64"
	"errors"
	"strings"

	"github.com/beevik/etree"
)

const (
	encryptionNS   = "http://www.w3.org/2001/04/xmlenc#"
	encryptionNS11 = "http://www.w3.org/2009/xmlenc11#"
)

// One error for every reason: telling them apart would help to guess the content.
var errEncrypted = errors.New("the assertion could not be decrypted")

// decrypt opens an assertion encrypted for key. It says nothing of who wrote it, because
// the public key is public: its signature is still to be checked.
func decrypt(encrypted *etree.Element, key *rsa.PrivateKey) (*etree.Element, error) {
	if key == nil {
		return nil, errors.New("the assertion is encrypted, and there is no key to decrypt it")
	}
	data := child(encrypted, encryptionNS, "EncryptedData")
	// It comes inside of the data or next to it.
	keys := inside(encrypted, encryptionNS, "EncryptedKey")
	if data == nil || len(keys) != 1 {
		return nil, errEncrypted
	}
	secret, err := openKey(keys[0], key)
	if err != nil {
		return nil, errEncrypted
	}
	content, err := openData(data, secret)
	if err != nil {
		return nil, errEncrypted
	}
	assertion, err := parse(content)
	if err != nil || !is(assertion, assertionNS, "Assertion") {
		return nil, errEncrypted
	}

	return assertion, nil
}

func openKey(encrypted *etree.Element, key *rsa.PrivateKey) ([]byte, error) {
	method := child(encrypted, encryptionNS, "EncryptionMethod")
	options := &rsa.OAEPOptions{Hash: crypto.SHA1, MGFHash: crypto.SHA1}
	switch attribute(child(method, signatureNS, "DigestMethod"), "Algorithm") {
	case "", "http://www.w3.org/2000/09/xmldsig#sha1":
	case "http://www.w3.org/2001/04/xmlenc#sha256":
		options.Hash = crypto.SHA256
	default:
		return nil, errEncrypted
	}
	switch attribute(method, "Algorithm") {
	case encryptionNS + "rsa-oaep-mgf1p":
	case encryptionNS11 + "rsa-oaep":
		switch attribute(child(method, encryptionNS11, "MGF"), "Algorithm") {
		case "", encryptionNS11 + "mgf1sha1":
		case encryptionNS11 + "mgf1sha256":
			options.MGFHash = crypto.SHA256
		default:
			return nil, errEncrypted
		}
	default:
		// The older RSA 1.5 can be decrypted by asking the server many times.
		return nil, errEncrypted
	}
	content, err := cipherValue(encrypted)
	if err != nil {
		return nil, err
	}

	return key.Decrypt(rand.Reader, content, options)
}

func openData(encrypted *etree.Element, secret []byte) ([]byte, error) {
	size, gcm := 0, false
	switch attribute(child(encrypted, encryptionNS, "EncryptionMethod"), "Algorithm") {
	case encryptionNS + "aes128-cbc":
		size = 16
	case encryptionNS + "aes256-cbc":
		size = 32
	case encryptionNS11 + "aes128-gcm":
		size, gcm = 16, true
	case encryptionNS11 + "aes256-gcm":
		size, gcm = 32, true
	}
	content, err := cipherValue(encrypted)
	if err != nil || size == 0 || len(secret) != size {
		return nil, errEncrypted
	}
	block, err := aes.NewCipher(secret)
	if err != nil {
		return nil, err
	}
	if gcm {
		sealed, err := cipher.NewGCM(block)
		if err != nil || len(content) < sealed.NonceSize() {
			return nil, errEncrypted
		}

		return sealed.Open(nil, content[:sealed.NonceSize()], content[sealed.NonceSize():], nil)
	}

	if len(content) < 2*aes.BlockSize || len(content)%aes.BlockSize != 0 {
		return nil, errEncrypted
	}
	start, content := content[:aes.BlockSize], content[aes.BlockSize:]
	cipher.NewCBCDecrypter(block, start).CryptBlocks(content, content)
	padding := int(content[len(content)-1])
	if padding == 0 || padding > aes.BlockSize {
		return nil, errEncrypted
	}

	return content[:len(content)-padding], nil
}

func cipherValue(el *etree.Element) ([]byte, error) {
	value := text(child(child(el, encryptionNS, "CipherData"), encryptionNS, "CipherValue"))

	return base64.StdEncoding.DecodeString(strings.Join(strings.Fields(value), ""))
}
