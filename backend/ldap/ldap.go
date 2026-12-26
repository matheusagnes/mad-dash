// Package ldap checks a password in the directory of a company, and reads who the person is
// and their groups. Nothing is copied: it asks each time somebody signs in, and now and then
// about who already did.
package ldap

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/netip"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-ldap/ldap/v3"

	"app/attributes"
	"app/models"
)

// Settings are the MD_LDAP_* variables.
type Settings struct {
	URL            string // MD_LDAP_URL, ldaps:// or ldap://
	StartTLS       bool   // MD_LDAP_STARTTLS
	AllowPlaintext bool   // MD_LDAP_ALLOW_PLAINTEXT
	CAFile         string // MD_LDAP_CA_FILE
	Timeout        time.Duration

	BindDN, BindPassword string // MD_LDAP_BIND_DN and MD_LDAP_BIND_PASSWORD, to look for people

	BaseDN     string // MD_LDAP_BASE_DN, where they are
	UserFilter string // MD_LDAP_USER_FILTER, with {login}
	Email      string // MD_LDAP_EMAIL_ATTRIBUTE
	Name       string // MD_LDAP_NAME_ATTRIBUTE
	Groups     string // MD_LDAP_GROUP_ATTRIBUTE, of the person
	Attributes string // MD_LDAP_ATTRIBUTES, "seller_code=employeeNumber; region", for the rules about rows

	// For a server that only keeps the people in the group.
	GroupBaseDN string // MD_LDAP_GROUP_BASE_DN
	GroupFilter string // MD_LDAP_GROUP_FILTER, with {dn}

	Organization string      // MD_LDAP_ORGANIZATION, the slug of the one that they enter
	Roles        string      // MD_LDAP_GROUP_ROLES, "BI Admins=admin; Sales=viewer"
	DefaultRole  models.Role // MD_LDAP_DEFAULT_ROLE, without any of the groups. Empty is no access
}

// Person is what the directory says about somebody.
type Person struct {
	Email, Name string
	Groups      []string
	Attributes  attributes.Values
}

// Client asks one directory. It keeps no connection open.
type Client struct {
	settings Settings
	roles    map[string]models.Role
	names    map[string]string // of the attributes
}

func New(settings Settings) *Client {
	roles, _ := settings.roles()
	names, _ := attributes.Names(settings.Attributes)

	return &Client{settings, roles, names}
}

func (c *Client) Enabled() bool        { return c.settings.URL != "" }
func (c *Client) Organization() string { return c.settings.Organization }

// roles reads the map. The name of a group may be its whole DN, which has equal signs.
func (s Settings) roles() (map[string]models.Role, error) {
	roles := map[string]models.Role{}
	for pair := range strings.SplitSeq(s.Roles, ";") {
		if strings.TrimSpace(pair) == "" {
			continue
		}
		cut := strings.LastIndex(pair, "=")
		if cut < 0 || !assignable(models.Role(strings.TrimSpace(pair[cut+1:]))) {
			return nil, fmt.Errorf("MD_LDAP_GROUP_ROLES has %q. It is like: BI Admins=admin; Sales=viewer. A directory gives admin, editor or viewer", strings.TrimSpace(pair))
		}
		roles[key(pair[:cut])] = models.Role(strings.TrimSpace(pair[cut+1:]))
	}

	return roles, nil
}

func key(group string) string { return strings.ToLower(strings.TrimSpace(group)) }

// Problem is why it could not work, or would not be safe.
func (s Settings) Problem() error {
	if s.URL == "" {
		return nil
	}
	address, err := url.Parse(s.URL)
	if err != nil || address.Host == "" || address.Scheme != "ldap" && address.Scheme != "ldaps" {
		return errors.New("MD_LDAP_URL is like ldaps://directory.example.com")
	}
	if address.Scheme == "ldap" && !s.StartTLS && !s.AllowPlaintext && !local(address.Hostname()) {
		return errors.New("the passwords would travel in the clear to MD_LDAP_URL. Use ldaps://, or turn on MD_LDAP_STARTTLS")
	}
	if s.BaseDN == "" || s.Organization == "" {
		return errors.New("MD_LDAP_URL also needs MD_LDAP_BASE_DN and MD_LDAP_ORGANIZATION")
	}
	if !strings.Contains(s.UserFilter, "{login}") {
		return errors.New("MD_LDAP_USER_FILTER needs {login}, or everybody would be the same person")
	}
	for name, filter := range map[string]string{"MD_LDAP_USER_FILTER": s.UserFilter, "MD_LDAP_GROUP_FILTER": s.GroupFilter} {
		if _, err := ldap.CompileFilter(strings.NewReplacer("{login}", "x", "{dn}", "x").Replace(filter)); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	roles, err := s.roles()
	if err != nil {
		return err
	}
	if s.DefaultRole != "" && !assignable(s.DefaultRole) {
		return errors.New("MD_LDAP_DEFAULT_ROLE is admin, editor or viewer")
	}
	if len(roles) == 0 && s.DefaultRole == "" {
		return errors.New("nobody could enter with LDAP. Set MD_LDAP_GROUP_ROLES, or MD_LDAP_DEFAULT_ROLE for everybody")
	}
	if _, err := attributes.Names(s.Attributes); err != nil {
		return fmt.Errorf("MD_LDAP_ATTRIBUTES: %w", err)
	}
	_, err = s.tls()

	return err
}

func assignable(role models.Role) bool {
	return role == models.Admin || role == models.Editor || role == models.Viewer
}

func local(host string) bool {
	address, err := netip.ParseAddr(host)

	return host == "localhost" || err == nil && address.IsLoopback()
}

func (s Settings) tls() (*tls.Config, error) {
	address, err := url.Parse(s.URL)
	if err != nil {
		return nil, err
	}
	trust := &tls.Config{ServerName: address.Hostname(), MinVersion: tls.VersionTLS12}
	if s.CAFile == "" {
		return trust, nil
	}
	content, err := os.ReadFile(s.CAFile)
	if err != nil {
		return nil, fmt.Errorf("MD_LDAP_CA_FILE: %w", err)
	}
	trust.RootCAs = x509.NewCertPool()
	if !trust.RootCAs.AppendCertsFromPEM(content) {
		return nil, errors.New("MD_LDAP_CA_FILE has no certificate")
	}

	return trust, nil
}

// Role is what the groups give: the highest one wins. Empty is no access.
func (c *Client) Role(groups []string) models.Role {
	var best models.Role
	for _, group := range groups {
		if role := c.roles[key(group)]; role != "" && !best.Includes(role) {
			best = role
		}
	}
	if best == "" {
		return c.settings.DefaultRole
	}

	return best
}

// Check returns the person whose login and password these are, or nil. An error is of the
// directory, and says nothing about the password.
func (c *Client) Check(login, password string) (*Person, error) {
	// A directory takes no password as somebody who does not want to say who they are, and
	// answers that all is well.
	if login == "" || password == "" {
		return nil, nil
	}
	connection, err := c.connect()
	if err != nil {
		return nil, err
	}
	defer connection.Close()

	entry, err := c.find(connection, login)
	if err != nil {
		return nil, err
	}
	if entry == nil {
		// Asks for a password anyway, or the time of the answer would tell who exists.
		_ = connection.Bind("cn=nobody,"+c.settings.BaseDN, password)

		return nil, nil
	}
	person, err := c.person(connection, entry)
	if err != nil {
		return nil, err
	}
	// The last thing, since from here on the connection is of the person.
	switch err := connection.Bind(entry.DN, password); {
	case ldap.IsErrorAnyOf(err, ldap.LDAPResultInvalidCredentials, ldap.LDAPResultInappropriateAuthentication,
		ldap.LDAPResultUnwillingToPerform, ldap.LDAPResultConstraintViolation, ldap.LDAPResultNoSuchObject):
		return nil, nil
	case err != nil:
		return nil, fmt.Errorf("ldap: %w", err)
	}

	return person, nil
}

// Look reads people again without their passwords, by the login of each one. Who is not there any
// more, or was turned off, is nil. A login of two people is left out, for it says nothing.
func (c *Client) Look(logins []string) (map[string]*Person, error) {
	connection, err := c.connect()
	if err != nil {
		return nil, err
	}
	defer connection.Close()

	found := make(map[string]*Person, len(logins))
	for _, login := range logins {
		entry, err := c.find(connection, login)
		if errors.Is(err, errShared) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if entry == nil || isOff(entry) {
			found[login] = nil

			continue
		}
		if found[login], err = c.person(connection, entry); err != nil {
			return nil, err
		}
	}

	return found, nil
}

const (
	// adControl has the switches of an account of Active Directory, and accountDisable is one.
	adControl      = "userAccountControl"
	accountDisable = 2
	// nsLock is the one of 389 Directory Server and FreeIPA.
	nsLock = "nsAccountLock"
)

func isOff(entry *ldap.Entry) bool {
	control, err := strconv.ParseInt(entry.GetEqualFoldAttributeValue(adControl), 10, 64)

	return err == nil && control&accountDisable != 0 || strings.EqualFold(entry.GetEqualFoldAttributeValue(nsLock), "true")
}

func (c *Client) person(connection *ldap.Conn, entry *ldap.Entry) (*Person, error) {
	person := &Person{
		Email: strings.TrimSpace(entry.GetEqualFoldAttributeValue(c.settings.Email)),
		Name:  strings.TrimSpace(entry.GetEqualFoldAttributeValue(c.settings.Name)),
	}
	person.Attributes = attributes.From(c.names, entry.GetEqualFoldAttributeValues)
	if person.Name == "" {
		person.Name = strings.TrimSpace(entry.GetEqualFoldAttributeValue("cn"))
	}
	var err error
	person.Groups, err = c.groups(connection, entry)

	return person, err
}

// connect enters as the account that looks for people, when there is one.
func (c *Client) connect() (*ldap.Conn, error) {
	trust, err := c.settings.tls()
	if err != nil {
		return nil, err
	}
	connection, err := ldap.DialURL(c.settings.URL, ldap.DialWithTLSConfig(trust), ldap.DialWithDialer(&net.Dialer{Timeout: c.settings.Timeout}))
	if err != nil {
		return nil, fmt.Errorf("ldap: %w", err)
	}
	connection.SetTimeout(c.settings.Timeout)
	if c.settings.StartTLS {
		if err := connection.StartTLS(trust); err != nil {
			connection.Close()

			return nil, fmt.Errorf("ldap: %w", err)
		}
	}
	if c.settings.BindDN != "" {
		if err := connection.Bind(c.settings.BindDN, c.settings.BindPassword); err != nil {
			connection.Close()

			return nil, fmt.Errorf("ldap: the account that looks for people cannot enter: %w", err)
		}
	}

	return connection, nil
}

var errShared = errors.New("ldap: more than one person has this address")

func (c *Client) find(connection *ldap.Conn, login string) (*ldap.Entry, error) {
	// A directory only answers with what it is asked for.
	wanted := append([]string{c.settings.Email, c.settings.Name, "cn", c.settings.Groups, adControl, nsLock}, slices.Sorted(maps.Values(c.names))...)
	found, err := c.search(connection, c.settings.BaseDN, strings.ReplaceAll(c.settings.UserFilter, "{login}", ldap.EscapeFilter(login)), 2, wanted...)
	if err != nil {
		return nil, err
	}
	// Two people with the same address: it is not known whose password to ask for.
	if len(found) > 1 {
		return nil, errShared
	}
	if len(found) == 0 || found[0].DN == "" {
		return nil, nil
	}

	return found[0], nil
}

// groups are the names and the whole DNs, so that the map may have either.
func (c *Client) groups(connection *ldap.Conn, entry *ldap.Entry) ([]string, error) {
	dns := entry.GetEqualFoldAttributeValues(c.settings.Groups)
	if c.settings.GroupBaseDN != "" {
		found, err := c.search(connection, c.settings.GroupBaseDN, strings.ReplaceAll(c.settings.GroupFilter, "{dn}", ldap.EscapeFilter(entry.DN)), 0, "1.1")
		if err != nil {
			return nil, err
		}
		for _, group := range found {
			dns = append(dns, group.DN)
		}
	}
	var groups []string
	for _, dn := range dns {
		groups = append(groups, dn)
		if parsed, err := ldap.ParseDN(dn); err == nil && len(parsed.RDNs) > 0 {
			groups = append(groups, parsed.RDNs[0].Attributes[0].Value)
		}
	}

	return groups, nil
}

func (c *Client) search(connection *ldap.Conn, base, filter string, most int, attributes ...string) ([]*ldap.Entry, error) {
	result, err := connection.Search(ldap.NewSearchRequest(base, ldap.ScopeWholeSubtree, ldap.NeverDerefAliases,
		most, int(c.settings.Timeout.Seconds()), false, filter, attributes, nil))
	if ldap.IsErrorWithCode(err, ldap.LDAPResultSizeLimitExceeded) && result != nil {
		return result.Entries, nil
	}
	if err != nil {
		return nil, fmt.Errorf("ldap: %w", err)
	}

	return result.Entries, nil
}
