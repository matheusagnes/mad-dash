package lake

import (
	"bufio"
	"compress/gzip"
	"encoding/json/v2"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"app/engine/transport"
)

func TestTypeOf(t *testing.T) {
	for _, c := range []struct{ engine, native, want string }{
		{transport.MySQL, "int(10) unsigned", Bigint}, {transport.MySQL, "int", Integer}, {transport.MySQL, "bigint(20) unsigned", "DECIMAL(20,0)"},
		{transport.MySQL, "tinyint(1)", Integer}, {transport.MySQL, "bit(1)", Bigint}, {transport.MySQL, "decimal(12,2) unsigned", "DECIMAL(12,2)"},
		{transport.MySQL, "decimal(65,30)", Double}, {transport.MySQL, "enum('a','b')", Text}, {transport.MySQL, "datetime(6)", Timestamp},
		{transport.MySQL, "time", Text}, {transport.MySQL, "longblob", ""}, {transport.MySQL, "json", Text}, {transport.MySQL, "year(4)", Integer},
		{transport.Postgres, "numeric", "DECIMAL(38,10)"}, {transport.Postgres, "numeric(10,4)", "DECIMAL(10,4)"}, {transport.Postgres, "timestamp with time zone", Moment},
		{transport.Postgres, "timestamp without time zone", Timestamp}, {transport.Postgres, "double precision", Double}, {transport.Postgres, "character varying", Text},
		{transport.Postgres, "ARRAY", Text}, {transport.Postgres, "USER-DEFINED", Text}, {transport.Postgres, "uuid", Text}, {transport.Postgres, "bytea", ""},
		{transport.Postgres, "bit", Text}, {transport.Postgres, "interval", Text}, {transport.Postgres, "boolean", Boolean},
		{transport.SQLite, "INTEGER", Bigint}, {transport.SQLite, "REAL", Double}, {transport.SQLite, "DATE", Date}, {transport.SQLite, "", Text}, {transport.SQLite, "NUMERIC", Double},
	} {
		if got, ok := TypeOf(c.engine, c.native); got != c.want || ok != (c.want != "") {
			t.Errorf("%s %s is %q, and not %q", c.engine, c.native, got, c.want)
		}
	}
}

func TestPages(t *testing.T) {
	table := &Table{
		Engine: transport.MySQL, Name: "or`ders", Key: []string{"store", "id"}, Changed: "updated_at",
		Columns: []Column{{Name: "id", Native: "int"}, {Name: "store", Native: "int"}, {Name: "flag", Native: "bit(1)"}, {Name: "cpf", Treatment: LeaveOut}, {Name: "updated_at"}},
	}
	since, until := Mark{Text: "2026-01-01", IsText: true}, Mark{Text: "2026-01-02", IsText: true}
	for what, c := range map[string]struct {
		r     Range
		after []Mark
		want  string
		args  []any
	}{
		"the first of all": {Range{}, nil, "SELECT `store`, `id`, `id`, `store`, `flag` + 0, `updated_at` FROM `or``ders` ORDER BY `or``ders`.`store`, `or``ders`.`id` LIMIT 10", nil},
		"the next of all": {Range{}, []Mark{{Number: 1}, {Number: 2}}, "SELECT `store`, `id`, `id`, `store`, `flag` + 0, `updated_at` FROM `or``ders`" +
			" WHERE `store` >= ? AND (`store` > ? OR `store` = ? AND `id` > ?) ORDER BY `or``ders`.`store`, `or``ders`.`id` LIMIT 10", []any{int64(1), int64(1), int64(1), int64(2)}},
		"what changed": {Range{Since: &since, Until: &until}, []Mark{since, {Number: 1}, {Number: 2}},
			"SELECT `updated_at`, `store`, `id`, `id`, `store`, `flag` + 0, `updated_at` FROM `or``ders` WHERE `updated_at` >= ? AND `updated_at` <= ?" +
				" AND `updated_at` >= ? AND (`updated_at` > ? OR `updated_at` = ? AND `store` > ? OR `updated_at` = ? AND `store` = ? AND `id` > ?)" +
				" ORDER BY `or``ders`.`updated_at`, `or``ders`.`store`, `or``ders`.`id` LIMIT 10",
			[]any{"2026-01-01", "2026-01-02", "2026-01-01", "2026-01-01", "2026-01-01", int64(1), "2026-01-01", int64(1), int64(2)}},
		"some days": {Range{Within: &Period{Column: "updated_at", From: "2026-01-01", To: "2026-02-01"}}, nil,
			"SELECT `store`, `id`, `id`, `store`, `flag` + 0, `updated_at` FROM `or``ders` WHERE `updated_at` >= ? AND `updated_at` < ? ORDER BY `or``ders`.`store`, `or``ders`.`id` LIMIT 10",
			[]any{"2026-01-01", "2026-02-01"}},
		"the keys": {Range{KeysOnly: true}, nil, "SELECT `store`, `id`, `id`, `store` FROM `or``ders` ORDER BY `or``ders`.`store`, `or``ders`.`id` LIMIT 10", nil},
	} {
		if query, args := table.Page(c.r, c.after, 10); query != c.want || !reflect.DeepEqual(args, c.args) {
			t.Errorf("%s:\n%s %v\n%s %v", what, query, args, c.want, c.args)
		}
	}
	table.Key, table.Engine = nil, transport.Postgres
	if query, _ := table.Page(Range{}, nil, 0); query != `SELECT "id", "store", "flag", "updated_at" FROM "or`+"`"+`ders"` {
		t.Errorf("without a key: %s", query)
	}
}

// SQLite reads a name in double quotes that is of no column as a text.
func TestAColumnThatIsGoneIsNoTextInSQLite(t *testing.T) {
	table := &Table{Engine: transport.SQLite, Name: "t", Key: []string{"id"}, Columns: []Column{{Name: "id"}, {Name: "total"}}}
	if query, _ := table.Page(Range{}, nil, 5); strings.Contains(query, `"`) || !strings.Contains(query, "`total`") {
		t.Error(query)
	}
}

func TestAColumnIsReadByTheNameThatItHasNow(t *testing.T) {
	table := &Table{Engine: transport.Postgres, Name: "t", Key: []string{"id"}, Changed: "at", Columns: []Column{
		{Name: "id", From: "code"}, {Name: "at", From: "changed at"}, {Name: "name"},
	}}
	mark := Mark{Number: 1}
	const page = `SELECT "changed at", "code", "code", "changed at", "name" FROM "t" WHERE "changed at" >= ? AND "changed at" <= ? ORDER BY "t"."changed at", "t"."code" LIMIT 5`
	if query, _ := table.Page(Range{Since: &mark, Until: &mark}, nil, 5); query != page {
		t.Errorf("%s\n%s", query, page)
	}
	if query, _ := table.Rows([][]Mark{{mark}}); query != `SELECT "code", "changed at", "name" FROM "t" WHERE ("code" = ?)` {
		t.Error(query)
	}
	if query := table.Latest(); query != `SELECT MAX("changed at") FROM "t"` {
		t.Error(query)
	}
}

func TestWhichTypesFit(t *testing.T) {
	for types, want := range map[[2]string]bool{
		{Integer, Bigint}: true, {Bigint, Integer}: true, {Date, Timestamp}: true, {Text, Date}: true, {"DECIMAL(10,2)", "DECIMAL(20,4)"}: true, {"DECIMAL(10,2)", Bigint}: true,
		{Double, "DECIMAL(10,2)"}: true, {Bigint, Text}: false, {"DECIMAL(38,0)", "DECIMAL(38,10)"}: false, {Timestamp, Moment}: false, {Bigint, Double}: false, {Integer, Boolean}: false,
	} {
		if Fits(types[0], types[1]) != want {
			t.Errorf("%s in %s: %v", types[1], types[0], !want)
		}
	}
}

func TestNumbersWithManyDigitsAreComparedExactly(t *testing.T) {
	table := &Table{Engine: transport.MySQL, Name: "t", Key: []string{"id", "code"}, Columns: []Column{
		{Name: "id", Native: "bigint(20) unsigned", Type: "DECIMAL(20,0)"}, {Name: "code", Native: "decimal(30,2)", Type: "DECIMAL(30,2)"},
	}}
	after := []Mark{{Text: "18446744073709551615", IsText: true}, {Text: "1.50", IsText: true}}
	const want = "SELECT `id`, `code`, `id`, `code` FROM `t` WHERE `id` >= CAST(CAST(? AS CHAR) AS UNSIGNED)" +
		" AND (`id` > CAST(CAST(? AS CHAR) AS UNSIGNED) OR `id` = CAST(CAST(? AS CHAR) AS UNSIGNED) AND `code` > CAST(? AS DECIMAL(30,2))) ORDER BY `t`.`id`, `t`.`code` LIMIT 10"
	if query, _ := table.Page(Range{}, after, 10); query != want {
		t.Errorf("%s\n%s", query, want)
	}
	const rows = "SELECT `id`, `code` FROM `t` WHERE (`id` = CAST(CAST(? AS CHAR) AS UNSIGNED) AND `code` = CAST(? AS DECIMAL(30,2))) OR (`id` = CAST(CAST(? AS CHAR) AS UNSIGNED) AND `code` = CAST(? AS DECIMAL(30,2)))"
	if query, args := table.Rows([][]Mark{after, after}); query != rows || len(args) != 4 {
		t.Errorf("%s %v\n%s", query, args, rows)
	}
	table.Engine = transport.Postgres
	if query, _ := table.Page(Range{}, after, 10); strings.Contains(query, "CAST") {
		t.Error(query)
	}
	for native, want := range map[string]bool{"enum('a','b')": false, "set('a')": false, "bit(1)": false, "time": false, "timestamp": true, "varchar(10)": true} {
		kind, _ := TypeOf(transport.MySQL, native)
		if CanOrder(transport.MySQL, Column{Native: native, Type: kind}) != want {
			t.Errorf("a key of %s: %v", native, !want)
		}
	}
}

func TestACopyThatWalksInCirclesStops(t *testing.T) {
	number := func(n int64) []Mark { return []Mark{{Number: n}} }
	text := func(n int) []Mark { return []Mark{{Text: strconv.Itoa(n), IsText: true}} }
	walk := Walk{}
	for n := range int64(1000) {
		if !walk.To(number(n)) {
			t.Fatalf("it stopped at %d", n)
		}
	}
	if walk.To(number(999)) || walk.To(number(500)) {
		t.Error("it went back")
	}
	for size := range 40 {
		walk, steps := Walk{}, 0
		for ; walk.To(text(steps % (size + 1))); steps++ {
			if steps > 1000 {
				t.Fatalf("it never saw a circle of %d", size+1)
			}
		}
	}
}

func TestNotes(t *testing.T) {
	for _, c := range []struct {
		name  string
		value any
		want  bool
	}{
		{"observacao", nil, true}, {"obsInterna", nil, true}, {"description", nil, true}, {"x", "ligou às 10 e pediu para Ana retornar", true}, {"cidade", "São Paulo", false}, {"obstaculo", nil, false},
	} {
		if IsProse(c.name, []any{c.value}) != c.want {
			t.Errorf("%s with %v", c.name, c.value)
		}
	}
	if !Rounded(transport.Postgres, "numeric") || Rounded(transport.Postgres, "numeric(20,2)") || !Rounded(transport.MySQL, "decimal(65,30)") || Rounded(transport.MySQL, "int") {
		t.Error("the numbers that lose digits are others")
	}
}

func TestMarks(t *testing.T) {
	for _, mark := range []Mark{{Number: 9007199254740993}, {Text: "9007199254740993", IsText: true}, {IsText: true}, {Number: -1}} {
		text, err := json.Marshal(mark)
		var again Mark
		if err != nil || json.Unmarshal(text, &again) != nil || again != mark {
			t.Errorf("%v came back as %v, by %s (%v)", mark, again, text, err)
		}
	}
	for from, want := range map[string]string{
		"2026-03-01 00:05:00":              "2026-02-28 23:55:00",
		"2026-03-01 00:05:00.123456":       "2026-02-28 23:55:00.123456",
		"2026-03-01 00:05:00.5-03":         "2026-02-28 23:55:00.5-03",
		"2026-03-01 00:05:00.5+05:30":      "2026-02-28 23:55:00.5+05:30",
		"2026-03-01 00:05:00.500 -03:00":   "2026-02-28 23:55:00.5 -03:00",
		"2026-03-01":                       "2026-02-28",
		"something that nobody has looked": "something that nobody has looked",
	} {
		if got := (Mark{Text: from, IsText: true}).Back(10 * time.Minute).Text; got != want {
			t.Errorf("before %s is %s, and not %s", from, got, want)
		}
	}
	if got := (Mark{Number: 5}).Back(time.Hour); got.Number != 5 {
		t.Errorf("a number went back to %d", got.Number)
	}
}

func TestDetect(t *testing.T) {
	of := func(values ...any) []any { return values }
	for _, c := range []struct {
		name   string
		sample []any
		want   Personal
	}{
		{"contato", of("ana@example.com", "bia@example.com", "caio@example.com.br", nil, "sem"), Email},
		{"codigo", of("529.982.247-25", "11144477735", "390.533.447-05"), Document},
		{"registro", of("11.222.333/0001-81", "11444777000161", "11.222.333/0001-81"), Document},
		{"registro", of("12.ABC.345/01DE-35", "12.ABC.345/01DE-35", "11.222.333/0001-81"), Document},
		{"codigo", of("12345678901", "11111111111", "98765432100", "12345678900"), ""},
		{"numero", of("4111 1111 1111 1111", "5555555555554444", "4012888888881881"), Card},
		{"numero", of(int64(4111111111111112), int64(1234567890123456)), ""},
		{"contato", of("+55 11 91234-5678", "(11) 3456-7890", "(21) 91234-5678"), Phone},
		{"cpfCliente", nil, Document}, {"CPF", nil, Document}, {"data_nascimento", nil, Birth}, {"dataNascimento", nil, Birth}, {"Zip Code", nil, Address},
		{"senha_hash", nil, Secret}, {"api_token", nil, Secret}, {"celular", nil, Phone}, {"tipo_sanguineo", nil, Health},
		{"cpfilter", nil, ""}, {"total", of(10.5, 11.5), ""}, {"emailed_at", nil, ""}, {"cidade", of("São Paulo"), ""}, {"description", of("write to ana@example.com now"), ""},
	} {
		if got := Detect(c.name, c.sample); got != c.want {
			t.Errorf("%s with %v is %q, and not %q", c.name, c.sample, got, c.want)
		}
	}
}

func TestTreatments(t *testing.T) {
	for text, want := range map[string]string{
		"joana@example.com": "j***@example.com", "+55 (11) 91234-5678": "***5678", "529.982.247-25": "***4725", "Élida": "É***", "": "", "@home": "@***",
	} {
		if got := masked("", text); got != want {
			t.Errorf("%q is hidden as %q, and not %q", text, got, want)
		}
	}
	for text, want := range map[string]string{"1990-12-31": "1990", "31/12/1990": "1990", "1990-12-31 00:00:00": "1990", "311290": "***", "19901231": "***"} {
		if got := masked(Birth, text); got != want {
			t.Errorf("born on %q is hidden as %q, and not %q", text, got, want)
		}
	}
	for _, c := range []struct {
		personal      Personal
		treatment     Treatment
		editor, admin bool
	}{
		{"", Keep, true, true}, {Email, Keep, false, true}, {Email, Mask, true, true}, {Health, Mask, false, false}, {Health, Code, true, true}, {Health, Keep, false, true},
		{Secret, Mask, false, false}, {Secret, Code, false, true}, {Secret, LeaveOut, true, true},
	} {
		if c.personal.Allows(c.treatment, false) != c.editor || c.personal.Allows(c.treatment, true) != c.admin {
			t.Errorf("%q with %q is for others than %v and %v", c.personal, c.treatment, c.editor, c.admin)
		}
	}
	one, two := &Hider{Key: []byte("one")}, &Hider{Key: []byte("two")}
	if one.Code(" Ana@example.com") != one.Code("ana@example.com") || one.Code("ana") == two.Code("ana") || len(one.Code("ana")) != 32 {
		t.Error("a code has to be the same for the same value, and other for another organization")
	}
}

func readLines(t *testing.T, path string) []string {
	t.Helper()
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	plain, err := gzip.NewReader(file)
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	scanner := bufio.NewScanner(plain)
	for scanner.Scan() {
		lines = append(lines, scanner.Text())
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}

	return lines
}

func TestFilesHaveNothingPersonal(t *testing.T) {
	path := filepath.Join(t.TempDir(), "1.json.gz")
	file, err := Create(path, []Column{
		{Name: "id", Type: Bigint}, {Name: `na"me`, Type: Text}, {Name: "price", Type: "DECIMAL(38,2)"}, {Name: "day", Type: Date}, {Name: "ok", Type: Boolean}, {Name: "rate", Type: Double},
		{Name: "cpf", Type: Text, Treatment: LeaveOut}, {Name: "email", Type: Text, Treatment: Mask}, {Name: "customer", Type: Bigint, Treatment: Code},
	}, &Hider{Key: []byte("key")})
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range [][]any{
		{int64(9007199254740993), "a\n\"b\"\\ é \x00\xff", "123456789012345678901234567890123456.78", "2026-01-02", true, 0.1, "529.982.247-25", "joana@example.com", int64(77)},
		{int64(2), nil, "NaN", "0000-00-00", false, "Infinity", nil, nil, nil},
		{int64(3), "", nil, "2026-00-10", nil, 1e300, "", "", ""},
	} {
		if err := file.Add(row); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("the file has its name before it is whole")
	}
	if err := file.Done(); err != nil {
		t.Fatal(err)
	}
	file.Discard()
	lines := readLines(t, path)
	want := []string{
		`{"id":9007199254740993,"na\"me":"a\n\"b\"\\ é \u0000�","price":"123456789012345678901234567890123456.78","day":"2026-01-02","ok":true,"rate":0.1,"email":"j***@example.com","customer":"` + (&Hider{Key: []byte("key")}).Code("77") + `"}`,
		`{"id":2,"ok":false}`,
		`{"id":3,"na\"me":"","rate":1e+300,"email":"","customer":""}`,
	}
	if !reflect.DeepEqual(lines, want) || file.Rows != 3 {
		t.Errorf("got\n%s\nand not\n%s", strings.Join(lines, "\n"), strings.Join(want, "\n"))
	}
}

func TestTableNames(t *testing.T) {
	for name, want := range map[string]string{
		"Orders": "orders", "Pedidos de Março": "pedidos_de_marco", "2026": "t_2026", "___": "t_", "日本": "t_", strings.Repeat("a", 90): strings.Repeat("a", 60), "schema.table": "schema_table",
	} {
		if got := TableName(name); strings.TrimRight(got, "_") != strings.TrimRight(want, "_") {
			t.Errorf("%s is %s, and not %s", name, got, want)
		}
	}
}

func TestPace(t *testing.T) {
	pace := &Pace{PerSecond: 1000}
	started := time.Now()
	for range 3 {
		if err := pace.After(t.Context(), 50); err != nil {
			t.Fatal(err)
		}
	}
	if took := time.Since(started); took < 100*time.Millisecond || took > time.Second {
		t.Errorf("150 rows at 1000 a second took %v", took)
	}
}
