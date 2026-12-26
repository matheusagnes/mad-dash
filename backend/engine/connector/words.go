package connector

// words are the titles of the columns and of the tables, in English, Portuguese and Spanish.
// The same name means the same thing in every connector, so that numbers of two networks can
// be put side by side. A test fails when a declared column has none.
var words = map[string][3]string{
	"account_id":   {"Account ID", "ID da conta", "ID de la cuenta"},
	"account_name": {"Account", "Conta", "Cuenta"},
	"date":         {"Date", "Data", "Fecha"},
	"read_at":      {"Read at", "Lido em", "Leído el"},
	"is_complete":  {"Complete data", "Dado completo", "Dato completo"},
}

var languages = map[string]int{"en": 0, "pt": 1, "es": 2}

// Title is the name of a column or of a table for people, or empty.
func Title(name, language string) string {
	found, ok := words[name]
	if !ok {
		return ""
	}

	return found[languages[language[:min(2, len(language))]]]
}
