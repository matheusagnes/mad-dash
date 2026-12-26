package meaning

import (
	"regexp"
	"slices"

	"app/engine/model"
)

// The names are the ones of databases in English and in Portuguese.
var (
	identifierName = regexp.MustCompile(`(?i)(^id$|_id$|^uuid$|_uuid$|^ulid$|_ulid$|^guid$|_guid$|^code$|_code$|^cpf$|^cnpj$|^zip$|_zip$|^cep$|^postal|^phone|_phone$)`)
	averageName    = regexp.MustCompile(`(?i)(rate|ratio|percent|pct|score|average|media|média|weight|peso|height|altura|temperature|latitude|longitude|^lat$|^lng$|^lon$)`)
	measureName    = regexp.MustCompile(`(?i)(total|amount|valor|value|revenue|receita|price|preco|preço|cost|custo|sales|venda|qty|quantity|quantidade|balance|saldo|fee|tax|imposto|discount|desconto|profit|lucro|spend|budget)`)
	ratioName      = regexp.MustCompile(`(?i)(rate|ratio|percent|pct|taxa|margin|margem|share|conversao|conversão|conversion)`)
	// The short ones have to be whole words: there is a fee in coffee.
	moneyName = regexp.MustCompile(`(?i)(total|amount|valor|revenue|receita|faturamento|price|preco|preço|cost|custo|sales|venda|balance|saldo|tarifa|imposto|discount|desconto|profit|lucro|spend|budget|orcamento|orçamento|payment|pagamento|salary|salario|salário)|(^|[^a-z])(tax|fee|mrr|arr|gmv|ticket)([^a-z]|$)`)
	proseName = regexp.MustCompile(`(?i)(description|descricao|descrição|comment|comentario|observ|note|nota|body|content|conteudo|conteúdo|message|mensagem|text|texto|json|payload|html|url|link|email|address|endereco|endereço|token|hash|password|senha|slug|path)`)

	moneyTypes = []string{"MONEY", "SMALLMONEY", "CURRENCY"}
	// Some of these cannot even be compared, which makes a query that counts them fail.
	proseTypes = []string{
		"BLOB", "JSON", "JSONB", "XML", "BYTEA", "BINARY", "VARBINARY", "IMAGE", "NTEXT",
		"POINT", "LINE", "LSEG", "BOX", "PATH", "POLYGON", "CIRCLE", "GEOMETRY", "GEOGRAPHY",
	}
)

// Column is what the database says of one.
type Column struct {
	Name, Native string
	Key          bool // primary or foreign
	// NotAdditive: somebody said that its numbers cannot be put together.
	NotAdditive bool
	// ReadAs is what its values are, when the type does not tell.
	ReadAs *model.ReadAs
}

func (c Column) Type() model.FieldType {
	if c.ReadAs != nil {
		return c.ReadAs.Type
	}

	return Type(c.Native)
}

// Identifies tells whether the column names a row, here or in another table. Adding up
// such numbers says nothing.
func (c Column) Identifies() bool { return c.Key || identifierName.MatchString(c.Name) }

// IsProse tells whether the column is not for grouping: descriptions, addresses, files.
func (c Column) IsProse() bool {
	return proseName.MatchString(c.Name) || slices.Contains(proseTypes, base(c.Native))
}

// Aggregation is what to do with the numbers of many rows.
func (c Column) Aggregation() model.Aggregation {
	if averageName.MatchString(c.Name) {
		return model.Avg
	}

	return model.Sum
}

// Weight is higher for the numbers that people look for first: money and volumes, then
// rates.
func (c Column) Weight() int {
	switch {
	case measureName.MatchString(c.Name):
		return 2
	case averageName.MatchString(c.Name):
		return 1
	}

	return 0
}

// Range is the lowest and the highest number seen in a column.
type Range struct{ Min, Max float64 }

// Semantic is the semantic type of a number. A share is only a percentage when its values
// are known to go from 0 to 1: a rate may be of anything.
func (c Column) Semantic(seen *Range) string {
	switch {
	case c.Type() != model.Number || c.Identifies():
		return ""
	case ratioName.MatchString(c.Name) && seen != nil && seen.Min >= 0 && seen.Max <= 1:
		return "percent"
	case slices.Contains(moneyTypes, base(c.Native)) || moneyName.MatchString(c.Name):
		return "currency"
	}

	return "quantity"
}
