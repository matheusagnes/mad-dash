package cells_test

import (
	"encoding/json/v2"
	"fmt"
	"strings"
	"testing"
	"time"

	"app/engine/cells"
	"app/engine/ordered"
)

func parse(t *testing.T, text string) (*cells.Sheet, error) {
	t.Helper()
	value, err := ordered.Decode([]byte(text))
	if err != nil {
		t.Fatal(err)
	}

	return cells.Parse(value, "sheet")
}

// one calculates a formula in the cell D1, next to 10, 4, and "north", over a row with 6 and nothing.
func one(t *testing.T, formula string) any {
	t.Helper()
	written, err := json.Marshal(formula)
	if err != nil {
		t.Fatal(err)
	}
	sheet, err := parse(t, `{"columns":[{},{},{},{}],"rows":[[10,4,"north",`+string(written)+`],[6,null]]}`)
	if err != nil {
		t.Fatal(err)
	}

	return sheet.Results()[0][3]
}

func TestFormulas(t *testing.T) {
	for formula, want := range map[string]any{
		"=A1+B1*2":               18.0,
		"=(A1+B1)*2":             28.0,
		"=10-4-3":                3.0,
		"=a1/$B$1":               2.5,
		"=-2^2":                  4.0,
		"=2^3^2":                 64.0,
		"=A1*10%":                1.0,
		"=-A1%":                  -0.1,
		"=.5+1.25":               1.75,
		"=SUM(A1:B2)":            20.0,
		"=sum(B2:A1; 1)":         21.0,
		"=SOMA(A1:C2)":           20.0,
		"=MÉDIA(A1:C2)":          20.0 / 3,
		"=COUNT(A1:C2)":          3.0,
		"=MIN(A1:B1)":            4.0,
		"=MAX(C1:C2)":            0.0,
		"=ROUND(A1/3, 2)":        3.33,
		"=ROUND(1234; -2)":       1200.0,
		"=ABS(B1-A1)":            6.0,
		"=IF(A1>B1, \"yes\", 1)": "yes",
		"=SE(B2=0; 0; A1/B2)":    0.0,
		"=IF(A1<>10, 1)":         0.0,
		"=C1=\"North\"":          1.0,
		"=C1=A1":                 0.0,
		"=C1&\" \"&B1":           "north 4",
		"=\"say \"\"hi\"\"\"":    `say "hi"`,
		"=B2":                    0.0,
		"text":                   "text",

		"=A1/B2":                             "#DIV/0!",
		"=AVERAGE(C1:C2)":                    "#DIV/0!",
		"=A1+C1":                             "#VALUE!",
		"=A1:B2":                             "#VALUE!",
		"=Z9":                                "#REF!",
		"=A0":                                "#REF!",
		"=NOW()":                             "#NAME?",
		"=north":                             "#NAME?",
		"=10^999":                            "#NUM!",
		"=(-1)^0.5":                          "#NUM!",
		"=D1+1":                              "#CYCLE!",
		"=SUM(A1:D1)":                        "#CYCLE!",
		"=":                                  "#ERROR!",
		"=A1+":                               "#ERROR!",
		"=1,5*2":                             "#ERROR!",
		"=(A1":                               "#ERROR!",
		"=A1 B1":                             "#ERROR!",
		"=IF(1)":                             "#ERROR!",
		"=A1:":                               "#ERROR!",
		"=A1#":                               "#ERROR!",
		"=" + strings.Repeat("(", 400) + "1": "#ERROR!",
	} {
		if got := one(t, formula); got != want {
			t.Errorf("%.40s gives %v, not %v", formula, got, want)
		}
	}
}

func TestAProblemGoesToWhoeverNeedsIt(t *testing.T) {
	sheet, err := parse(t, `{"columns":[{},{},{}],"rows":[["=1/0","=A1+1","=IF(1, 2, A1)"],["=B2","=C2","=A2"]]}`)
	if err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(sheet.Results()); got != "[[#DIV/0! #DIV/0! 2] [#CYCLE! #CYCLE! #CYCLE!]]" {
		t.Error(got)
	}
}

// The largest sheet where every cell asks for all the ones before it.
func TestASheetCannotTakeLong(t *testing.T) {
	var rows []string
	for i := range cells.MaxRows {
		row := make([]string, cells.MaxColumns)
		for j := range row {
			row[j] = fmt.Sprintf(`"=SUM(A1:%s%d)"`, cells.Name(j), max(i, 1))
		}
		rows = append(rows, "["+strings.Join(row, ",")+"]")
	}
	columns := strings.TrimSuffix(strings.Repeat("{},", cells.MaxColumns), ",")
	sheet, err := parse(t, `{"columns":[`+columns+`],"rows":[`+strings.Join(rows, ",")+`]}`)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	results := sheet.Results()
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("it took %s", took)
	}
	if len(results) != cells.MaxRows {
		t.Errorf("%d rows", len(results))
	}
}

func TestWhatIsNoSheetIsRefused(t *testing.T) {
	for name, text := range map[string]string{
		"nothing": `null`, "no columns": `{"columns":[],"rows":[]}`, "no rows": `{"columns":[{}]}`,
		"many columns":   `{"columns":[` + strings.Repeat("{},", cells.MaxColumns) + `{}],"rows":[]}`,
		"many rows":      `{"columns":[{}],"rows":[` + strings.Repeat("[],", cells.MaxRows) + `[]]}`,
		"a wide row":     `{"columns":[{}],"rows":[[1,2]]}`,
		"a list in it":   `{"columns":[{}],"rows":[[[1]]]}`,
		"a long text":    `{"columns":[{}],"rows":[["` + strings.Repeat("x", 501) + `"]]}`,
		"another format": `{"columns":[{"format":{"kind":"url"}}],"rows":[]}`,
		"a long name":    `{"columns":[{"label":"` + strings.Repeat("x", 121) + `"}],"rows":[]}`,
	} {
		if sheet, err := parse(t, text); err == nil {
			t.Errorf("%s: accepted as %+v", name, sheet)
		}
	}
}

func TestATableHasTheResults(t *testing.T) {
	sheet, err := parse(t, `{"columns":[{"label":" Branch "},{"label":"Goal","format":{"kind":"currency","currency":"BRL","decimals":0}}],"rows":[["South",10],["Total","=B1*2"],["",null]]}`)
	if err != nil {
		t.Fatal(err)
	}
	got, err := json.Marshal(sheet.Table())
	if err != nil {
		t.Fatal(err)
	}
	want := `{"type":"table","columns":[{"key":"A","label":"Branch"},{"key":"B","label":"Goal","align":"right","format":{"kind":"currency","currency":"BRL","decimals":0}}],` +
		`"rows":[{"A":"South","B":10},{"A":"Total","B":20},{"A":null,"B":null}]}`
	if string(got) != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
