package lake

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Personal is what a column says about a person.
type Personal string

const (
	Document Personal = "document" // CPF, CNPJ, passport…
	Card     Personal = "card"
	Email    Personal = "email"
	Phone    Personal = "phone"
	Address  Personal = "address"
	Birth    Personal = "birth"
	Health   Personal = "health"
	Secret   Personal = "secret" // a password, or what is used as one
)

// Treatment is what is done with a column before anything of it is written.
type Treatment string

const (
	Keep     Treatment = ""
	LeaveOut Treatment = "leave_out"
	// Mask leaves enough for a person to recognize a value that they know.
	Mask Treatment = "mask"
	// Code changes a value into another that is always the same, so that tables can still be
	// joined by it. Whoever has the key can find out who it is: it is still personal.
	Code Treatment = "code"
)

// Suggested leaves out what is personal. Whoever wants some of it has to say so.
func (p Personal) Suggested() Treatment {
	if p == "" {
		return Keep
	}

	return LeaveOut
}

// Allows tells who may do what with a column. The start of the code of a disease already says
// which kind it is, and the ends of a password are a part of it.
func (p Personal) Allows(t Treatment, admin bool) bool {
	switch {
	case p == "" || t == LeaveOut:
		return true
	case t == Mask:
		return p != Health && p != Secret
	case t == Code:
		return p != Secret || admin
	}

	return admin
}

// By the name of the column, in Portuguese, English and Spanish. The words are whole: cpf in
// cpf_cliente, and not in cpfilter.
var names = []struct {
	personal Personal
	words    *regexp.Regexp
}{
	{Secret, words(`senha|password|passwd|pwd|contrase[nñ]a|secret|segredo|token|api_?key|remember_token|hash_senha|password_hash`)},
	{Document, words(`cpf|cnpj|cpf_?cnpj|rg|ssn|passaporte|passport|cnh|pis|dni|nif|cuit|curp|rfc|documento|document_number|tax_id`)},
	{Card, words(`cartao|cart[aã]o|numero_cartao|card_?number|credit_card|cc_number|pan|cvv|cvc`)},
	{Email, words(`e_?mails?|correo`)},
	{Phone, words(`telefones?|phones?|celular|mobile|whats_?app|fone|tel`)},
	{Address, words(`endere[cç]o|address|address_line_?\d?|logradouro|rua|street|cep|zip|zip_?code|postal_?code|direcci[oó]n`)},
	{Birth, words(`nascimento|data_nascimento|dt_nasc(imento)?|birth_?(day|date)|date_of_birth|dob|fecha_nacimiento`)},
	{Health, words(`cid(10)?|diagn[oó]stico|diagnosis|doen[cç]a|disease|tipo_sanguineo|blood_type|alergias?|allergies`)},
}

func words(list string) *regexp.Regexp {
	return regexp.MustCompile(`(?:^|_)(?:` + list + `)(?:_|$)`)
}

var wordStart = regexp.MustCompile(`([a-z0-9])([A-Z])`)

func plainName(name string) string {
	plain := strings.ToLower(wordStart.ReplaceAllString(name, "${1}_$2"))

	return strings.NewReplacer(" ", "_", "-", "_", ".", "_").Replace(plain)
}

// Detect looks at the name of a column and at some of its values. The values are only looked
// at here: no one else gets them.
func Detect(name string, sample []any) Personal {
	var texts []string
	for _, cell := range sample {
		switch cell := cell.(type) {
		case string:
			if text := strings.TrimSpace(cell); text != "" {
				texts = append(texts, text)
			}
		case int64:
			texts = append(texts, fmt.Sprint(cell))
		}
	}
	// What a value is says more than what somebody called it.
	for _, kind := range []struct {
		personal Personal
		is       func(string) bool
	}{{Email, isEmail}, {Document, isDocument}, {Card, isCard}, {Phone, isPhone}} {
		found := 0
		for _, text := range texts {
			if kind.is(text) {
				found++
			}
		}
		// Some are wrong in every table that people fill in.
		if found >= 3 && found*10 >= len(texts)*6 || found > 0 && found == len(texts) && len(texts) < 3 {
			return kind.personal
		}
	}
	plain := plainName(name)
	for _, one := range names {
		if one.words.MatchString(plain) {
			return one.personal
		}
	}

	return ""
}

var prose = words(`observa[cç][aã]o|observa[cç][oõ]es|obs|coment[aá]rios?|comments?|notas?|notes?|mensagem|mensagens|messages?|mensajes?|descri[cç][aã]o|description|descripci[oó]n|detalhes?|details?|anota[cç][oõ]es|motivo|reason|historico`)

// IsProse tells whether a column has what people write, by its name or because some of its
// values are whole sentences.
func IsProse(name string, sample []any) bool {
	return prose.MatchString(plainName(name)) || slices.ContainsFunc(sample, func(cell any) bool {
		text, _ := cell.(string)

		return len(strings.Fields(text)) >= 6
	})
}

var email = regexp.MustCompile(`^[^\s@]+@[^\s@]+\.[^\s@]{2,}$`)

func isEmail(text string) bool { return email.MatchString(text) }

func digitsOf(text, allowed string) string {
	var digits strings.Builder
	for _, r := range text {
		switch {
		case r >= '0' && r <= '9':
			digits.WriteRune(r)
		case !strings.ContainsRune(allowed, r):
			return ""
		}
	}

	return digits.String()
}

var company = regexp.MustCompile(`^[0-9A-Z]{12}[0-9]{2}$`)

// isDocument checks the last digits of a CPF or CNPJ, so a number of an order is not one. The
// first ones of a CNPJ can be letters, which count by their place in ASCII.
func isDocument(text string) bool {
	digits := strings.NewReplacer(".", "", "-", "", "/", "", " ", "").Replace(text)
	switch {
	case len(digits) == 11 && digitsOf(digits, "") != "":
		return strings.Trim(digits, digits[:1]) != "" && checks(digits, 9, 10, 11) && checks(digits, 10, 11, 11)
	case company.MatchString(digits):
		return strings.Trim(digits, digits[:1]) != "" && checks(digits, 12, 5, 9) && checks(digits, 13, 6, 9)
	}

	return false
}

// checks compares the digit at a position with the sum of the ones before it. The weights go
// down from first to 2, and begin again at most.
func checks(digits string, at, first, most int) bool {
	sum, weight := 0, first
	for i := range at {
		sum += int(digits[i]-'0') * weight
		if weight--; weight < 2 {
			weight = most
		}
	}
	digit := 11 - sum%11
	if digit > 9 {
		digit = 0
	}

	return int(digits[at]-'0') == digit
}

func isCard(text string) bool {
	digits := digitsOf(text, " -")
	if len(digits) < 13 || len(digits) > 19 || strings.Trim(digits, digits[:1]) == "" || digits[0] < '2' || digits[0] > '6' {
		return false
	}
	sum := 0
	for i := range len(digits) {
		digit := int(digits[len(digits)-1-i] - '0')
		if i%2 == 1 {
			if digit *= 2; digit > 9 {
				digit -= 9
			}
		}
		sum += digit
	}

	return sum%10 == 0
}

// isPhone needs more than digits, because anything can be a number.
func isPhone(text string) bool {
	digits := digitsOf(text, " +()-.")

	return len(digits) >= 8 && len(digits) <= 15 && len(digits) < len(text) && (text[0] == '+' || text[0] == '(')
}

// Hider treats the cells of the columns that are personal.
type Hider struct {
	// Key makes the codes of an organization different from the ones of another.
	Key []byte
	// Before are the keys that made codes in the past. A value is looked for by the codes of all of
	// them, and written with the one of Key.
	Before [][]byte
	// Erased are the codes of the people who may not come back, by the column that says who it is.
	Erased map[string]map[string]bool
}

func (h *Hider) erased(columns []Column, row []any) bool {
	if len(h.Erased) == 0 {
		return false
	}
	for i, column := range columns {
		codes := h.Erased[column.Name]
		if codes == nil || row[i] == nil {
			continue
		}
		if slices.ContainsFunc(h.Codes(fmt.Sprint(value(column.Type, row[i]))), func(code string) bool { return codes[code] }) {
			return true
		}
	}

	return false
}

func (h *Hider) treat(column Column, cell any) any {
	switch {
	case column.Treatment == LeaveOut:
		return nil
	case cell == nil || cell == "":
		return cell
	}
	switch column.Treatment {
	case Mask:
		return masked(column.Personal, fmt.Sprint(cell))
	case Code:
		return h.Code(fmt.Sprint(cell))
	}

	return cell
}

// Code is always the same for a value: spaces around it and capital letters do not count.
func (h *Hider) Code(text string) string {
	return code(h.Key, strings.ToLower(strings.TrimSpace(text)))
}

// Codes are the ones that a value has with each key, beginning with the one of now.
func (h *Hider) Codes(text string) []string {
	text = strings.ToLower(strings.TrimSpace(text))
	codes := []string{code(h.Key, text)}
	for _, key := range h.Before {
		codes = append(codes, code(key, text))
	}

	return codes
}

// Prints tell which keys there are without saying what they are, in the order of Codes.
func (h *Hider) Prints() []string {
	const about = "which key made these codes"
	prints := []string{code(h.Key, about)}
	for _, key := range h.Before {
		prints = append(prints, code(key, about))
	}

	return prints
}

func code(key []byte, text string) string {
	made := hmac.New(sha256.New, key)
	made.Write([]byte(text))

	return hex.EncodeToString(made.Sum(nil)[:16])
}

var year = regexp.MustCompile(`(?:^|\D)([0-9]{4})(?:\D|$)`)

func masked(personal Personal, text string) string {
	text = strings.TrimSpace(text)
	if personal == Birth {
		if found := year.FindStringSubmatch(text); found != nil {
			return found[1]
		}

		return "***"
	}
	if name, domain, ok := strings.Cut(text, "@"); ok && name != "" {
		return firstOf(name) + "***@" + domain
	}
	// The last digits of a number, and the first letter of anything else.
	digits := strings.Map(func(r rune) rune {
		if r < '0' || r > '9' {
			return -1
		}

		return r
	}, text)
	if len(digits) >= 8 {
		return "***" + digits[len(digits)-4:]
	}
	if text == "" {
		return ""
	}

	return firstOf(text) + "***"
}

func firstOf(text string) string {
	for _, r := range text {
		return string(r)
	}

	return ""
}
