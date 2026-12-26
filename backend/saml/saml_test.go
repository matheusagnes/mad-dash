package saml_test

import (
	"compress/flate"
	"crypto"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"fmt"
	"io"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/beevik/etree"
	dsig "github.com/russellhaering/goxmldsig"

	"app/saml"
	"app/tests/idp"
)

const (
	acs     = "https://bi.example.test/acs"
	service = "https://bi.example.test/metadata"
)

var now = time.Date(2026, 3, 2, 12, 0, 0, 0, time.UTC)

func setup(t testing.TB) (idp.Provider, saml.Trust, idp.Answer) {
	t.Helper()
	provider := idp.New(t, "https://idp.example.test", now.AddDate(-1, 0, 0))
	trust := saml.Trust{
		EntityID: service, ACS: acs, Issuer: provider.EntityID, Certificates: []*x509.Certificate{provider.Certificate},
		NameIDFormat: "urn:oasis:names:tc:SAML:1.1:nameid-format:emailAddress", Skew: time.Minute,
	}

	return provider, trust, idp.Answer{
		Service: service, ACS: acs, InResponseTo: "_request", Email: "ada@acme.test", Name: "Ada", Groups: []string{"Staff", "BI"}, Now: now,
	}
}

func read(trust saml.Trust, content string) (*saml.Assertion, error) {
	return trust.Read(idp.Encode(content), saml.AnswersTo("_request"), now)
}

func TestReadsWhatTheProviderSigned(t *testing.T) {
	provider, trust, answer := setup(t)
	assertion := provider.Assertion(answer)
	for name, content := range map[string]string{
		"assertion": provider.Response(answer, provider.Sign(t, assertion)),
		"response":  provider.Sign(t, provider.Response(answer, assertion)),
		"both":      provider.Sign(t, provider.Response(answer, provider.Sign(t, assertion))),
		"sha512":    provider.Response(answer, provider.Sign(t, assertion, dsig.RSASHA512SignatureMethod)),
		"declared":  "<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n" + provider.Response(answer, provider.Sign(t, assertion)) + "\n",
	} {
		said, err := read(trust, content)
		if err != nil {
			t.Errorf("%s: %v", name, err)

			continue
		}
		if said.Email("email") != "ada@acme.test" || said.Name("name") != "Ada" || !slices.Equal(said.Values("https://claims.example.test/groups"), []string{"Staff", "BI"}) {
			t.Errorf("%s: %+v", name, said)
		}
		if !said.Until.Equal(now.Add(6 * time.Minute)) {
			t.Errorf("%s: until %s", name, said.Until)
		}
	}
}

// evil is the assertion of somebody else, that the provider did not sign.
func evil(provider idp.Provider, answer idp.Answer) *etree.Element {
	answer.Email = "boss@acme.test"
	document := etree.NewDocument()
	if err := document.ReadFromString(provider.Assertion(answer)); err != nil {
		panic(err)
	}

	return document.Root()
}

// The eight ways to wrap a signature described in "On Breaking SAML: Be Whoever You Want
// to Be" (USENIX Security 2012).
func TestWrappedSignatures(t *testing.T) {
	provider, trust, answer := setup(t)
	assertion := provider.Sign(t, provider.Assertion(answer))
	inAssertion := provider.Response(answer, assertion)
	inResponse := provider.Sign(t, provider.Response(answer, provider.Assertion(answer)))
	find := func(el *etree.Element, tag string) *etree.Element {
		for _, child := range el.ChildElements() {
			if child.Tag == tag {
				return child
			}
		}
		t.Fatalf("no %s", tag)

		return nil
	}
	// Each one starts with a good answer, and returns what is sent.
	response := func(change func(forged, original, signature *etree.Element)) string {
		original := idp.Parse(t, inResponse)
		signature := find(original, "Signature")
		forged := original.Copy()
		forged.RemoveChild(find(forged, "Signature"))
		forged.CreateAttr("ID", "_forged")
		forged.RemoveChild(find(forged, "Assertion"))
		forged.AddChild(evil(provider, answer))
		original.RemoveChild(signature)
		change(forged, original, signature)

		return idp.Write(t, forged)
	}
	within := func(change func(root, original, forged *etree.Element)) string {
		root := idp.Parse(t, inAssertion)
		change(root, find(root, "Assertion"), evil(provider, answer))

		return idp.Write(t, root)
	}
	attacks := map[string]string{
		"1": response(func(forged, original, signature *etree.Element) {
			signature.AddChild(original)
			forged.AddChild(signature)
		}),
		"2": response(func(forged, original, signature *etree.Element) {
			forged.AddChild(original)
			forged.AddChild(signature)
		}),
		"3": within(func(root, original, forged *etree.Element) { root.InsertChildAt(original.Index(), forged) }),
		"4": within(func(root, original, forged *etree.Element) {
			root.RemoveChild(original)
			forged.AddChild(original)
			root.AddChild(forged)
		}),
		"5": within(func(root, original, forged *etree.Element) {
			signature := find(original, "Signature")
			original.RemoveChild(signature)
			forged.AddChild(signature)
			root.InsertChildAt(original.Index(), forged)
		}),
		"6": within(func(root, original, forged *etree.Element) {
			signature := find(original, "Signature")
			root.RemoveChild(original)
			original.RemoveChild(signature)
			signature.AddChild(original)
			forged.AddChild(signature)
			root.AddChild(forged)
		}),
		"7": within(func(root, original, forged *etree.Element) {
			root.InsertChildAt(original.Index(), etree.NewElement("samlp:Extensions"))
			find(root, "Extensions").AddChild(forged)
		}),
		"8": within(func(root, original, forged *etree.Element) {
			signature := find(original, "Signature")
			root.RemoveChild(original)
			original.RemoveChild(signature)
			signature.CreateElement("ds:Object").AddChild(original)
			forged.AddChild(signature)
			root.AddChild(forged)
		}),
		"the same id": within(func(root, original, forged *etree.Element) {
			signature := find(original, "Signature")
			forged.CreateAttr("ID", original.SelectAttrValue("ID", ""))
			root.RemoveChild(original)
			forged.AddChild(signature)
			root.AddChild(forged)
		}),
		"the same id in the response": response(func(forged, original, signature *etree.Element) {
			forged.CreateAttr("ID", original.SelectAttrValue("ID", ""))
			forged.AddChild(signature)
		}),
	}
	for name, content := range attacks {
		if !strings.Contains(content, "boss@acme.test") {
			t.Fatalf("%s does not attack", name)
		}
		if said, err := read(trust, content); err == nil {
			t.Errorf("wrapped %s: signed in as %s", name, said.Email("email"))
		}
	}
}

func TestAnswersThatAreRefused(t *testing.T) {
	provider, trust, answer := setup(t)
	other := idp.New(t, provider.EntityID, now.AddDate(-1, 0, 0))
	replace := func(from, to string) func(string) string {
		return func(assertion string) string {
			if !strings.Contains(assertion, from) {
				t.Fatalf("no %q in the assertion", from)
			}

			return strings.Replace(assertion, from, to, 1)
		}
	}
	at := func(moved time.Duration) string { return `NotOnOrAfter="` + now.Add(moved).Format(time.RFC3339) + `"` }
	end := at(5 * time.Minute)

	// The provider signed all of these.
	for name, edit := range map[string]func(string) string{
		"another audience":            replace("<saml:Audience>"+service, "<saml:Audience>https://other.example.test"),
		"no audience":                 replace("<saml:AudienceRestriction><saml:Audience>"+service+"</saml:Audience></saml:AudienceRestriction>", ""),
		"two restrictions, one other": replace("</saml:Conditions>", "<saml:AudienceRestriction><saml:Audience>x</saml:Audience></saml:AudienceRestriction></saml:Conditions>"),
		"another recipient":           replace(`Recipient="`+acs, `Recipient="https://other.example.test/acs`),
		"no recipient":                replace(`Recipient="`+acs+`"`, ""),
		"another request":             replace(`InResponseTo="_request"`, `InResponseTo="_other"`),
		"no request":                  replace(`InResponseTo="_request"`, ""),
		"another issuer":              replace("<saml:Issuer>"+provider.EntityID, "<saml:Issuer>https://evil.example.test"),
		"no conditions":               replace("saml:Conditions NotBefore", "saml:Other NotBefore"),
		"confirmation expired":        replace(end+` InResponseTo`, at(-2*time.Minute)+` InResponseTo`),
		"confirmation without end":    replace(end+` InResponseTo`, "InResponseTo"),
		"conditions expired":          replace(end+"><saml:Aud", at(-2*time.Minute)+"><saml:Aud"),
		"not valid yet":               replace(`NotBefore="2026-03-02T11:59:00Z"`, `NotBefore="2026-03-02T12:02:00Z"`),
		"a date in words":             replace(`NotBefore="2026-03-02T11:59:00Z"`, `NotBefore="yesterday"`),
		"for who holds a key":         replace("cm:bearer", "cm:holder-of-key"),
		"no name":                     replace("saml:NameID Format", "saml:BaseID Format"),
		"another format of name":      replace("nameid-format:emailAddress", "nameid-format:persistent"),
		"another version":             replace(`Version="2.0"`, `Version="1.1"`),
	} {
		answer := answer
		answer.Edit = edit
		content := provider.Assertion(answer)
		if strings.Contains(content, "saml:Other") {
			content = strings.Replace(content, "</saml:Conditions>", "</saml:Other>", 1)
		}
		if strings.Contains(content, "saml:BaseID") {
			content = strings.Replace(content, "</saml:NameID>", "</saml:BaseID>", 1)
		}
		if said, err := read(trust, provider.Response(answer, provider.Sign(t, content))); err == nil {
			t.Errorf("%s: accepted as %s", name, said.NameID)
		}
	}

	good := provider.Assertion(answer)
	signed := provider.Sign(t, good)
	response := provider.Response(answer, signed)
	for name, content := range map[string]string{
		"nothing signed":      provider.Response(answer, good),
		"another key":         other.Response(answer, other.Sign(t, good)),
		"edited":              strings.Replace(response, ">ada@acme.test<", ">boss@acme.test<", 1),
		"SHA-1":               provider.Response(answer, provider.Sign(t, good, dsig.RSASHA1SignatureMethod)),
		"SHA-1 inside":        strings.Replace(response, "http://www.w3.org/2001/04/xmlenc#sha256", "http://www.w3.org/2000/09/xmldsig#sha1", 1),
		"another transform":   strings.Replace(response, `Transform Algorithm="http://www.w3.org/2001/10/xml-exc-c14n#"`, `Transform Algorithm="http://www.w3.org/TR/1999/REC-xslt-19991116"`, 1),
		"the whole document":  strings.Replace(response, `URI="#_a`, `URI="" Other="#_a`, 1),
		"two signatures":      provider.Response(answer, provider.Sign(t, signed)),
		"another destination": strings.Replace(response, `Destination="`+acs, `Destination="https://other.example.test/acs`, 1),
		"it failed":           strings.Replace(response, "status:Success", "status:Requester", 1),
		"no assertion":        provider.Response(answer, ""),
		"two assertions":      provider.Response(answer, signed+signed),
		"a DTD":               `<!DOCTYPE a [<!ENTITY e SYSTEM "file:///etc/passwd">]>` + response,
		"an entity":           `<!DOCTYPE a [<!ENTITY e "boss">]>` + strings.Replace(response, ">ada@", ">&e;@", 1),
		"a style sheet":       `<?xml-stylesheet href="https://evil.example.test"?>` + response,
		"two documents":       response + response,
		"an assertion alone":  signed,
		"very deep":           strings.Repeat("<a>", 5000) + strings.Repeat("</a>", 5000),
		"too long":            response + strings.Repeat(" ", saml.MaxBytes),
		"many attributes":     strings.Replace(response, "<samlp:Response ", "<samlp:Response "+many(), 1),
		"nothing":             "",
		"empty signature":     provider.Response(answer, strings.Replace(good, "</saml:Assertion>", `<ds:Signature xmlns:ds="http://www.w3.org/2000/09/xmldsig#"/></saml:Assertion>`, 1)),
	} {
		if content == response {
			t.Fatalf("%s changes nothing", name)
		}
		if said, err := read(trust, content); err == nil {
			t.Errorf("%s: accepted as %s", name, said.NameID)
		}
	}

	if _, err := trust.Read(idp.Encode(response), saml.Unsolicited, now); err == nil {
		t.Error("the answer to a request was taken for one without it")
	}
	trust.SignedResponse = true
	if _, err := read(trust, response); err == nil {
		t.Error("the response had to be signed")
	}
	trust.SignedResponse = false
	if _, err := trust.Read(idp.Encode(response), saml.AnswersTo("_request"), now.AddDate(20, 0, 0)); err == nil {
		t.Error("an old answer was accepted")
	}
	late := answer
	late.Now = now.AddDate(10, 0, 0)
	content := provider.Response(late, provider.Sign(t, provider.Assertion(late)))
	if _, err := trust.Read(idp.Encode(content), saml.AnswersTo("_request"), late.Now); err == nil {
		t.Error("the certificate had expired")
	}
}

func many() string {
	var all strings.Builder
	for i := range 60 {
		fmt.Fprintf(&all, `xmlns:n%d="urn:n%d" `, i, i)
	}

	return all.String()
}

// A comment is not signed. Reading only the text before it would turn a name that the
// provider vouched for into another one.
func TestCommentsDoNotCutTheName(t *testing.T) {
	provider, trust, answer := setup(t)
	answer.Email = "ada@acme.test.evil.test"
	content := provider.Response(answer, provider.Sign(t, provider.Assertion(answer)))
	content = strings.Replace(content, "ada@acme.test.evil.test", "ada@acme.test<!-- -->.evil.test", 1)
	said, err := read(trust, content)
	if err != nil {
		t.Fatal(err)
	}
	if said.NameID != "ada@acme.test.evil.test" {
		t.Errorf("read %q", said.NameID)
	}
}

func encrypt(t *testing.T, to *rsa.PublicKey, content, method string) string {
	t.Helper()
	secret, padded := make([]byte, 32), []byte(content)
	rand.Read(secret)
	block, err := aes.NewCipher(secret)
	if err != nil {
		t.Fatal(err)
	}
	var sealed []byte
	if strings.HasSuffix(method, "gcm") {
		gcm, err := cipher.NewGCM(block)
		if err != nil {
			t.Fatal(err)
		}
		nonce := make([]byte, gcm.NonceSize())
		rand.Read(nonce)
		sealed = gcm.Seal(nonce, nonce, padded, nil)
	} else {
		missing := aes.BlockSize - len(padded)%aes.BlockSize
		padded = append(padded, make([]byte, missing-1)...)
		padded = append(padded, byte(missing))
		sealed = make([]byte, aes.BlockSize+len(padded))
		rand.Read(sealed[:aes.BlockSize])
		cipher.NewCBCEncrypter(block, sealed[:aes.BlockSize]).CryptBlocks(sealed[aes.BlockSize:], padded)
	}
	key, err := rsa.EncryptOAEP(crypto.SHA1.New(), rand.Reader, to, secret, nil)
	if err != nil {
		t.Fatal(err)
	}

	return `<saml:EncryptedAssertion><xenc:EncryptedData xmlns:xenc="http://www.w3.org/2001/04/xmlenc#"><xenc:EncryptionMethod Algorithm="` + method + `"/>` +
		`<ds:KeyInfo xmlns:ds="http://www.w3.org/2000/09/xmldsig#"><xenc:EncryptedKey><xenc:EncryptionMethod Algorithm="http://www.w3.org/2001/04/xmlenc#rsa-oaep-mgf1p"/>` +
		`<xenc:CipherData><xenc:CipherValue>` + base64.StdEncoding.EncodeToString(key) + `</xenc:CipherValue></xenc:CipherData></xenc:EncryptedKey></ds:KeyInfo>` +
		`<xenc:CipherData><xenc:CipherValue>` + base64.StdEncoding.EncodeToString(sealed) + `</xenc:CipherValue></xenc:CipherData></xenc:EncryptedData></saml:EncryptedAssertion>`
}

func TestEncryptedAssertions(t *testing.T) {
	const cbc, gcm = "http://www.w3.org/2001/04/xmlenc#aes256-cbc", "http://www.w3.org/2009/xmlenc11#aes256-gcm"
	provider, trust, answer := setup(t)
	ours := idp.New(t, "us", now)
	trust.Key = ours.Key
	signed := provider.Sign(t, provider.Assertion(answer))
	for _, method := range []string{cbc, gcm} {
		said, err := read(trust, provider.Response(answer, encrypt(t, &ours.Key.PublicKey, signed, method)))
		if err != nil || said.NameID != "ada@acme.test" {
			t.Errorf("%s: %v, %v", method, said, err)
		}
	}

	// Everybody has the public key, so encrypting proves nothing.
	unsigned := encrypt(t, &ours.Key.PublicKey, provider.Assertion(answer), gcm)
	good := encrypt(t, &ours.Key.PublicKey, signed, gcm)
	for name, content := range map[string]string{
		"not signed":       unsigned,
		"next to another":  good + provider.Assertion(answer),
		"for another key":  encrypt(t, &provider.Key.PublicKey, signed, gcm),
		"not an assertion": encrypt(t, &ours.Key.PublicKey, "<a/>", gcm),
		"with a DTD":       encrypt(t, &ours.Key.PublicKey, "<!DOCTYPE a>"+signed, gcm),
		"empty":            strings.Replace(good, "<xenc:CipherValue>", "<xenc:CipherValue></xenc:CipherValue><xenc:CipherValue>", 2),
		"another method":   strings.Replace(good, gcm, "http://www.w3.org/2001/04/xmlenc#tripledes-cbc", 1),
		"RSA 1.5":          strings.Replace(good, "rsa-oaep-mgf1p", "rsa-1_5", 1),
		"short":            strings.Replace(encrypt(t, &ours.Key.PublicKey, "", cbc), "aes256-cbc", "aes256-cbc", 1),
	} {
		if said, err := read(trust, provider.Response(answer, content)); err == nil {
			t.Errorf("%s: accepted as %s", name, said.NameID)
		}
	}
	if _, err := read(trust, provider.Sign(t, provider.Response(answer, unsigned))); err != nil {
		t.Errorf("the signature of the response covers it: %v", err)
	}
	trust.Key = nil
	if _, err := read(trust, provider.Response(answer, good)); err == nil {
		t.Error("decrypted without a key")
	}
}

func TestRequests(t *testing.T) {
	provider, _, _ := setup(t)
	request := saml.NewRequest(service, acs, "email", `https://idp.example.test/sso?a=1&b="2"`, now)
	address, err := request.Address(provider.Key)
	if err != nil {
		t.Fatal(err)
	}
	query, _ := strings.CutPrefix(address, `https://idp.example.test/sso?a=1&b="2"&`)
	content, signature, _ := strings.Cut(query, "&Signature=")
	decoded, err := url.QueryUnescape(signature)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := base64.StdEncoding.DecodeString(decoded)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(content))
	if err := rsa.VerifyPKCS1v15(&provider.Key.PublicKey, crypto.SHA256, sum[:], raw); err != nil {
		t.Errorf("the signature of the query: %v", err)
	}
	values, err := url.ParseQuery(content)
	if err != nil {
		t.Fatal(err)
	}
	short, err := base64.StdEncoding.DecodeString(values.Get("SAMLRequest"))
	if err != nil {
		t.Fatal(err)
	}
	document, err := io.ReadAll(flate.NewReader(strings.NewReader(string(short))))
	if err != nil {
		t.Fatal(err)
	}
	root := idp.Parse(t, string(document))
	if root.SelectAttrValue("ID", "") != request.ID || root.SelectAttrValue("AssertionConsumerServiceURL", "") != acs ||
		root.SelectAttrValue("Destination", "") != request.To || values.Get("RelayState") != request.RelayState {
		t.Errorf("asked with %s", document)
	}

	request.To = `javascript:alert(1)`
	page, err := request.Page()
	if err != nil || strings.Contains(page, "javascript:") {
		t.Errorf("the page runs a script: %s, %v", page, err)
	}
}

func TestMetadata(t *testing.T) {
	provider, _, _ := setup(t)
	body := base64.StdEncoding.EncodeToString(provider.Certificate.Raw)
	key := func(use, certificate string) string {
		return `<KeyDescriptor` + use + `><KeyInfo xmlns="http://www.w3.org/2000/09/xmldsig#"><X509Data><X509Certificate>` + certificate + `</X509Certificate></X509Data></KeyInfo></KeyDescriptor>`
	}
	document := `<EntitiesDescriptor xmlns="urn:oasis:names:tc:SAML:2.0:metadata"><EntityDescriptor entityID="a-service"><SPSSODescriptor/></EntityDescriptor>` +
		`<EntityDescriptor entityID="the-provider"><IDPSSODescriptor>` + key(` use="signing"`, body) + key("", body) + key(` use="encryption"`, "not read") +
		`<NameIDFormat>persistent</NameIDFormat><NameIDFormat>nameid-format:emailAddress</NameIDFormat>` +
		`<SingleSignOnService Binding="urn:oasis:names:tc:SAML:2.0:bindings:HTTP-POST" Location="https://idp.example.test/post"/>` +
		`<SingleSignOnService Binding="urn:oasis:names:tc:SAML:2.0:bindings:HTTP-Redirect" Location="https://idp.example.test/redirect"/>` +
		`</IDPSSODescriptor></EntityDescriptor></EntitiesDescriptor>`
	found, err := saml.ReadMetadata(document)
	if err != nil {
		t.Fatal(err)
	}
	if found.EntityID != "the-provider" || found.SSOURL != "https://idp.example.test/redirect" || found.NameIDFormat != "nameid-format:emailAddress" || len(found.Certificates) != 1 {
		t.Errorf("read %+v", found)
	}
	for name, bad := range map[string]string{
		"another document":     "<a/>",
		"a DTD":                "<!DOCTYPE a>" + document,
		"a broken certificate": strings.Replace(document, body, "AAAA", 1),
	} {
		if _, err := saml.ReadMetadata(bad); err == nil {
			t.Errorf("%s was read", name)
		}
	}
}
