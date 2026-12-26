package ldap

import (
	"slices"
	"strings"
	"testing"
	"time"

	"app/ldap/ldaptest"
	"app/models"
)

var finder = ldaptest.Entry{DN: "cn=finder,dc=example,dc=com", Password: "finds"}

func settings(server *ldaptest.Server) Settings {
	return Settings{
		URL: server.URL, Timeout: 2 * time.Second, BindDN: finder.DN, BindPassword: finder.Password,
		BaseDN: "ou=people,dc=example,dc=com", UserFilter: "(&(objectClass=person)(mail={login}))",
		Email: "mail", Name: "displayName", Groups: "memberOf", GroupFilter: "(|(member={dn})(uniqueMember={dn}))",
		Organization: "acme", Roles: "BI Admins=admin; cn=Sales,ou=groups,dc=example,dc=com=viewer",
	}
}

func somebody(name string, attributes map[string][]string) ldaptest.Entry {
	entry := ldaptest.Entry{
		DN: "uid=" + name + ",ou=people,dc=example,dc=com", Password: name + " knows",
		Attributes: map[string][]string{"objectClass": {"person"}, "mail": {name + "@example.com"}, "displayName": {strings.ToUpper(name)}},
	}
	for key, values := range attributes {
		entry.Attributes[key] = values
	}

	return entry
}

func TestThePasswordOfTheDirectory(t *testing.T) {
	ana := somebody("ana", map[string][]string{"memberOf": {"cn=BI Admins,ou=groups,dc=example,dc=com"}})
	server := ldaptest.New(t, finder, ana, somebody("bia", nil))
	client := New(settings(server))

	person, err := client.Check("ANA@example.com", "ana knows")
	if err != nil || person == nil {
		t.Fatalf("%v, %v", person, err)
	}
	if person.Email != "ana@example.com" || person.Name != "ANA" || !slices.Contains(person.Groups, "BI Admins") {
		t.Errorf("read %+v", person)
	}
	for name, c := range map[string][2]string{
		"another password":        {"ana@example.com", "wrong"},
		"the one of somebody":     {"ana@example.com", "bia knows"},
		"no password":             {"ana@example.com", ""},
		"nobody":                  {"carla@example.com", "ana knows"},
		"no login":                {"", "ana knows"},
		"a filter as the address": {"*", "ana knows"},
		"half of a filter":        {"ana@example.com)(objectClass=*", "ana knows"},
	} {
		if person, err := client.Check(c[0], c[1]); person != nil || err != nil {
			t.Errorf("%s: %+v, %v", name, person, err)
		}
	}
}

func TestWhatIsNotAboutThePasswordIsAnError(t *testing.T) {
	twice := somebody("ana", nil)
	twice.DN = "uid=ana,ou=old,ou=people,dc=example,dc=com"
	server := ldaptest.New(t, finder, somebody("ana", nil), twice)
	if person, err := New(settings(server)).Check("ana@example.com", "ana knows"); person != nil || err == nil {
		t.Errorf("two people with one address: %+v, %v", person, err)
	}
	wrong := settings(server)
	wrong.BindPassword = "old"
	if _, err := New(wrong).Check("bia@example.com", "x"); err == nil {
		t.Error("the account that looks for people could not enter, and nobody was told")
	}
	server.Break(true)
	if _, err := New(settings(server)).Check("ana@example.com", "ana knows"); err == nil {
		t.Error("a server that does not work looks like a wrong password")
	}
	gone := settings(server)
	gone.URL = "ldap://127.0.0.1:1"
	if _, err := New(gone).Check("ana@example.com", "ana knows"); err == nil {
		t.Error("a server that is not there looks like a wrong password")
	}
}

func TestGroupsThatKeepTheirPeople(t *testing.T) {
	ana := somebody("ana", nil)
	server := ldaptest.New(t, finder, ana,
		ldaptest.Entry{DN: "cn=Sales,ou=groups,dc=example,dc=com", Attributes: map[string][]string{"uniqueMember": {ana.DN}}},
		ldaptest.Entry{DN: "cn=BI Admins,ou=groups,dc=example,dc=com", Attributes: map[string][]string{"member": {"uid=bia"}}})
	asking := settings(server)
	asking.GroupBaseDN = "ou=groups,dc=example,dc=com"
	person, err := New(asking).Check("ana@example.com", "ana knows")
	if err != nil || person == nil {
		t.Fatalf("%v, %v", person, err)
	}
	if role := New(asking).Role(person.Groups); role != models.Viewer {
		t.Errorf("%q from %v", role, person.Groups)
	}
}

func TestTheHighestGroupWins(t *testing.T) {
	client := New(settings(&ldaptest.Server{}))
	for _, c := range []struct {
		groups []string
		role   models.Role
	}{
		{nil, ""},
		{[]string{"Sales"}, ""}, // only the whole DN is in the map
		{[]string{"CN=Sales,OU=groups,DC=example,DC=com"}, models.Viewer},
		{[]string{"cn=sales,ou=groups,dc=example,dc=com", "bi admins"}, models.Admin},
	} {
		if role := client.Role(c.groups); role != c.role {
			t.Errorf("%v: %q", c.groups, role)
		}
	}
}

func TestSettingsThatWouldNotWork(t *testing.T) {
	good := settings(&ldaptest.Server{URL: "ldaps://directory.example.com"})
	if err := good.Problem(); err != nil {
		t.Fatal(err)
	}
	if err := (Settings{}).Problem(); err != nil {
		t.Errorf("without LDAP: %v", err)
	}
	for says, change := range map[string]func(*Settings){
		"in the clear":           func(s *Settings) { s.URL = "ldap://directory.example.com" },
		"is like ldaps://":       func(s *Settings) { s.URL = "directory.example.com" },
		"MD_LDAP_BASE_DN":        func(s *Settings) { s.BaseDN = "" },
		"MD_LDAP_ORGANIZATION":   func(s *Settings) { s.Organization = "" },
		"needs {login}":          func(s *Settings) { s.UserFilter = "(objectClass=person)" },
		"MD_LDAP_USER_FILTER:":   func(s *Settings) { s.UserFilter = "(mail={login}" },
		"admin, editor or":       func(s *Settings) { s.Roles = "Bosses=owner" },
		"MD_LDAP_DEFAULT_ROLE i": func(s *Settings) { s.DefaultRole = "owner" },
		"nobody could enter":     func(s *Settings) { s.Roles = "" },
		"MD_LDAP_CA_FILE":        func(s *Settings) { s.CAFile = "/nowhere" },
	} {
		changed := good
		change(&changed)
		if err := changed.Problem(); err == nil || !strings.Contains(err.Error(), says) {
			t.Errorf("%s: %v", says, err)
		}
	}
	plain := good
	plain.URL, plain.StartTLS = "ldap://directory.example.com", true
	if err := plain.Problem(); err != nil {
		t.Errorf("with StartTLS: %v", err)
	}
}

func TestReadingPeopleAgain(t *testing.T) {
	off, locked := somebody("bia", map[string][]string{"userAccountControl": {"66050"}}), somebody("caio", map[string][]string{"nsAccountLock": {"TRUE"}})
	on := somebody("ana", map[string][]string{"userAccountControl": {"512"}, "memberOf": {"cn=BI Admins,ou=groups,dc=example,dc=com"}, "employeeNumber": {"42"}})
	twice := somebody("dora", nil)
	twice.DN = "uid=dora,ou=old,ou=people,dc=example,dc=com"
	server := ldaptest.New(t, finder, on, off, locked, somebody("dora", nil), twice)
	asks := settings(server)
	asks.Attributes = "seller_code=employeeNumber"
	found, err := New(asks).Look([]string{"ana@example.com", "bia@example.com", "caio@example.com", "dora@example.com", "gone@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	ana := found["ana@example.com"]
	if ana == nil || !slices.Contains(ana.Groups, "BI Admins") || !slices.Equal(ana.Attributes["seller_code"], []string{"42"}) {
		t.Errorf("read %+v", ana)
	}
	for _, name := range []string{"bia", "caio", "gone"} {
		if person, said := found[name+"@example.com"]; person != nil || !said {
			t.Errorf("%s: %+v, %v", name, person, said)
		}
	}
	if person, said := found["dora@example.com"]; said {
		t.Errorf("two people with one address say %+v", person)
	}
	server.Break(true)
	if found, err := New(asks).Look([]string{"ana@example.com"}); err == nil {
		t.Errorf("a directory that does not work says %v", found)
	}
}
