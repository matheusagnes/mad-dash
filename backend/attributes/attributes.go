// Package attributes keeps what the organization knows about each member, like the code of
// a seller or their region, for the rules about which rows they read.
package attributes

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"go.laravel.com/db"

	"app/models"
	"app/tenant"
)

const (
	Most        = 50 // attributes of a member, from each origin
	MostValues  = 1000
	LongestText = 255
)

// Origins say who gives an attribute, and the first one that has it wins. What an
// administrator wrote is for that person and on purpose. SCIM tells of a change when it
// happens, and the others only when somebody signs in.
var Origins = []models.Source{models.Local, models.SCIM, models.SAML, models.LDAP, models.OIDC, models.Host}

// Values has the values of each attribute. One that is there without any opens nothing.
type Values map[string][]string

var name = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

func IsName(text string) bool { return name.MatchString(text) }

// Text reads what a directory sent for one attribute. What cannot be kept is left out,
// which opens less, never more.
func Text(sent any) []string {
	values := []string{}
	add := func(text string) {
		text = strings.TrimSpace(text)
		if text != "" && utf8.ValidString(text) && !strings.ContainsRune(text, 0) && utf8.RuneCountInString(text) <= LongestText &&
			len(values) < MostValues && !slices.Contains(values, text) {
			values = append(values, text)
		}
	}
	switch sent := sent.(type) {
	case string:
		add(sent)
	case bool:
		add(strconv.FormatBool(sent))
	case int64:
		add(strconv.FormatInt(sent, 10))
	case float64:
		if math.Abs(sent) <= 1<<53 { // past that it may already be another number
			add(strconv.FormatFloat(sent, 'f', -1, 64))
		}
	case []string:
		for _, one := range sent {
			add(one)
		}
	case []any:
		for _, one := range sent {
			if _, nested := one.([]any); !nested {
				for _, text := range Text(one) {
					add(text)
				}
			}
		}
	}

	return values
}

// Names reads a setting like "seller_code=employeeNumber; region": the attribute, and what
// the directory calls it when that is not the same.
func Names(setting string) (map[string]string, error) {
	names := map[string]string{}
	for part := range strings.SplitSeq(setting, ";") {
		if strings.TrimSpace(part) == "" {
			continue
		}
		attribute, theirs, other := strings.Cut(part, "=")
		attribute, theirs = strings.TrimSpace(attribute), strings.TrimSpace(theirs)
		if !other {
			theirs = attribute
		}
		if !IsName(attribute) || theirs == "" || names[attribute] != "" {
			return nil, fmt.Errorf("%q is not like: seller_code=employeeNumber; region. An attribute has small letters, digits and _, and is there once", strings.TrimSpace(part))
		}
		names[attribute] = theirs
	}
	if len(names) > Most {
		return nil, fmt.Errorf("there are more than %d attributes", Most)
	}

	return names, nil
}

// From reads the attributes that a directory has under other names. The ones it does not
// send are not there, so another origin can give them.
func From(names map[string]string, read func(theirs string) []string) Values {
	given := Values{}
	for attribute, theirs := range names {
		if values := Text(read(theirs)); len(values) > 0 {
			given[attribute] = values
		}
	}

	return given
}

// Set replaces everything that an origin said about a member.
func Set(ctx context.Context, user int64, origin models.Source, given Values) error {
	return db.Transaction(ctx, func(ctx context.Context) error {
		_, err := tenant.Query[models.MemberAttributes](ctx).WhereEq("user_id", user).WhereEq("source", origin).Delete(ctx)
		if err != nil || len(given) == 0 {
			return err
		}
		written, err := json.Marshal(given, json.Deterministic(true))
		if err != nil {
			return err
		}

		return tenant.Create(ctx, &models.MemberAttributes{UserID: user, Source: origin, Values: string(written)})
	})
}

// SetEverywhere is Set in each organization of a person, for a provider that answers for
// the whole installation.
func SetEverywhere(ctx context.Context, user int64, origin models.Source, given Values) error {
	memberships, err := tenant.Unscoped[models.Membership]("the provider of the installation answers for the person in all of their organizations").
		WhereEq("user_id", user).WhereNull("deactivated_at").With("organization").Get(ctx)
	if err != nil {
		return err
	}
	for _, m := range memberships {
		if err := Set(tenant.WithOrganization(ctx, m.Organization), user, origin, given); err != nil {
			return err
		}
	}

	return nil
}

// Given is what each origin says about the members, by the id of the user.
func Given(ctx context.Context, users ...int64) (map[int64]map[models.Source]Values, error) {
	query := tenant.Query[models.MemberAttributes](ctx)
	if len(users) > 0 {
		query = query.WhereIn("user_id", users)
	}
	rows, err := query.OrderBy("id").Get(ctx)
	if err != nil {
		return nil, err
	}
	given := map[int64]map[models.Source]Values{}
	for _, row := range rows {
		values := Values{}
		if err := json.Unmarshal([]byte(row.Values), &values); err != nil {
			return nil, fmt.Errorf("the attributes %d: %w", row.ID, err)
		}
		if given[row.UserID] == nil {
			given[row.UserID] = map[models.Source]Values{}
		}
		given[row.UserID][row.Source] = values
	}

	return given, nil
}

// Of is what the rules use about one member.
func Of(ctx context.Context, user int64) (Values, error) {
	given, err := Given(ctx, user)

	return Winning(given[user]), err
}

// Winning puts together what the origins say. The values of one attribute come from only
// one of them: together they would open what neither says.
func Winning(given map[models.Source]Values) Values {
	winning := Values{}
	for _, origin := range slices.Backward(Origins) {
		maps.Copy(winning, given[origin])
	}

	return winning
}
