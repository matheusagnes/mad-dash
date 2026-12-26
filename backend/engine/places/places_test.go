package places

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"app/engine/failure"
)

func TestEveryWayToWriteAPlace(t *testing.T) {
	for written, want := range map[string]string{"sp": "SP", "São  Paulo": "SP", "parana": "PR", "53": "DF", "BR-RJ": "RJ", "Lisboa": "", "": ""} {
		if uf, isKnown := Find(written); uf != want || isKnown != (want != "") {
			t.Errorf("the state %q is %q", written, uf)
		}
	}
	paulista := Of("SP")
	for written, want := range map[string]string{
		"Campinas": "3509502", "CAMPINAS - SP": "3509502", "campinas/sp": "3509502", "Campinas (SP)": "3509502", "3509502": "3509502", "350950": "3509502",
		"Santa Barbara D Oeste": "3545803", "Embu Guaçu": "3515103", "São Paulo": "3550308",
		"Campinas - GO": "", "Niterói": "", "3304557": "", "SP": "", "": "",
	} {
		if one, _ := paulista.Find(written); one.Code != want {
			t.Errorf("the municipality %q is %q", written, one.Code)
		}
	}
	if Of("XX") != nil || Of("") != nil {
		t.Error("there is a region that is not a state")
	}
}

func TestCountriesAndMicroregions(t *testing.T) {
	for key, places := range map[string]map[string]string{
		World: {
			"Brasil": "BR", "brazil": "BR", "BRA": "BR", "br": "BR", "EUA": "US", "United States": "US", "Estados Unidos": "US", "Irã": "IR", "Irão": "IR", "Vietnã": "VN", "Alemanha": "DE", "Germany": "DE", "Allemagne": "DE", "Pays-Bas": "NL",
			"Reino Unido": "GB", "UK": "GB", "Holanda": "NL", "Coreia do Sul": "KR", "Cabo Verde": "CV", "Singapura": "SG", "Atlantis": "", "": "",
		},
		"SP-micro": {"Campinas": "35032", "campinas - SP": "35032", "35032": "35032", "Porto Velho": ""},
		"BR-micro": {"Campinas": "35032", "Cascavel - PR": "41023", "Cascavel CE": "23015", "Cascavel": ""},
	} {
		region := Of(key)
		for written, want := range places {
			if one, isKnown := region.Find(written); one.Code != want || isKnown != (want != "") {
				t.Errorf("%s: %q is %q", key, written, one.Code)
			}
		}
	}
	if got := Of("BR-micro").Count(); got != 557 {
		t.Errorf("there are %d microregions", got)
	}
	for _, key := range Keys() {
		if frame := Of(key).Frame; frame.Width == 0 || frame.At[0] == 0 {
			t.Errorf("%s is nowhere on Earth", key)
		}
	}
}

func TestAPlaceIsWhereItIsDrawn(t *testing.T) {
	// The capital is inside of its own outline, or near it, in every map that has it.
	for key, code := range map[string]string{"SP": "3550308", "SP-micro": "35061", "BR-micro": "35061", World: "BR"} {
		region := Of(key)
		x, y, isInside := region.Frame.Place(-23.55, -46.63)
		var path string
		var file struct {
			Places [][]string `json:"places"`
		}
		if err := json.Unmarshal(region.File, &file); err != nil {
			t.Fatal(err)
		}
		for _, place := range file.Places {
			if place[0] == code {
				path = place[2]
			}
		}
		left, right, top, bottom := corners(t, path)
		if !isInside || x < left || x > right || y < top || y > bottom {
			t.Errorf("%s: São Paulo is at %.0f, %.0f, and its outline goes from %.0f, %.0f to %.0f, %.0f", key, x, y, left, top, right, bottom)
		}
	}
	if _, _, isInside := StatesFrame.Place(38.72, -9.14); isInside {
		t.Error("Lisbon is in Brazil")
	}
	latitude, longitude := StatesFrame.Earth(300, 300)
	if x, y, _ := StatesFrame.Place(latitude, longitude); math.Abs(x-300) > .01 || math.Abs(y-300) > .01 {
		t.Errorf("there and back is %f, %f", x, y)
	}
}

// corners reads paths of M, l, h, v and z.
func corners(t *testing.T, path string) (left, right, top, bottom float64) {
	t.Helper()
	left, top = math.Inf(1), math.Inf(1)
	var x, y float64
	for _, part := range regexp.MustCompile(`([Mlhvz])([^Mlhvz]*)`).FindAllStringSubmatch(path, -1) {
		var numbers []float64
		for _, text := range regexp.MustCompile(`-?\d+`).FindAllString(part[2], -1) {
			n, err := strconv.ParseFloat(text, 64)
			if err != nil {
				t.Fatal(err)
			}
			numbers = append(numbers, n)
		}
		switch part[1] {
		case "M":
			x, y = numbers[0], numbers[1]
		case "h":
			x += numbers[0]
		case "v":
			y += numbers[0]
		case "l":
			for i := 0; i < len(numbers); i += 2 {
				x, y = x+numbers[i], y+numbers[i+1]
				left, right, top, bottom = min(left, x), max(right, x), min(top, y), max(bottom, y)
			}
		}
		left, right, top, bottom = min(left, x), max(right, x), min(top, y), max(bottom, y)
	}

	return left, right, top, bottom
}

func TestTheMapInsideOfAPlace(t *testing.T) {
	for _, c := range []struct{ key, written, want string }{
		{World, "Brasil", ""}, {"", "São Paulo", "SP"}, {"BR-micro", "Campinas", "SP"}, {"SP-micro", "Campinas", "SP"},
	} {
		if inside, ok := Into(c.key, c.written); !ok || inside != c.want {
			t.Errorf("inside of %s in %q is %q", c.written, c.key, inside)
		}
	}
	for key, written := range map[string]string{World: "Portugal", "": "Lisboa", "SP": "Campinas", "SP-micro": "Lisboa"} {
		if inside, ok := Into(key, written); ok {
			t.Errorf("inside of %s in %q is %q", written, key, inside)
		}
	}
}

func geo(features ...string) string {
	return `{"type":"FeatureCollection","features":[` + strings.Join(features, ",") + `]}`
}

func feature(properties, geometry string) string {
	return `{"type":"Feature","properties":` + properties + `,"geometry":` + geometry + `}`
}

const square = `{"type":"Polygon","coordinates":[[[-47,-23],[-46,-23],[-46,-22],[-46.5,-22],[-47,-22],[-47,-23]]]}`

func TestCleanKeepsOnlyOutlinesAndNames(t *testing.T) {
	region, err := Clean([]byte(geo(
		feature(`{"area":" North  Zone ","secret":"42","x":"<img src=x onerror=alert(1)>"}`, square),
		feature(`{"area":7}`, `{"type":"MultiPolygon","coordinates":[[[[-45,-23],[-44,-23],[-44,-22],[-45,-23]]],[[[-43.99,-22],[-43.99,-22],[-43.99,-22]]]]}`),
		feature(`{"area":"north zone"}`, `{"type":"Polygon","coordinates":[[[-46,-23],[-45.5,-23],[-45.5,-22.5],[-46,-23]]]}`),
	)), "area")
	if err != nil {
		t.Fatal(err)
	}
	if region.Count() != 2 || strings.Contains(string(region.File), "42") || strings.Contains(string(region.File), "img") {
		t.Errorf("got %s", region.File)
	}
	one, isKnown := region.Find("NORTH ZONE")
	if !isKnown || one.Code != "s1" || one.Name != "North Zone" {
		t.Errorf("got %+v", one)
	}
	// Four corners: the point in the middle of a side says nothing.
	if !strings.Contains(string(region.File), `["s1","North Zone","M0 360l332 0 0-360-332 0z`) && !strings.Contains(string(region.File), `"M0 `) {
		t.Errorf("got %s", region.File)
	}
	if x, y, isInside := region.Frame.Place(-22.5, -46.5); !isInside || x <= 0 || y <= 0 {
		t.Errorf("got %f, %f", x, y)
	}
}

func TestADrawingFromAFileIsOnlyOutlinesAndNames(t *testing.T) {
	clean, err := Clean([]byte(geo(feature(`{"name":"A & B"}`, square), feature(`{"name":"Dot"}`, `{"type":"Polygon","coordinates":[[[-46.5,-22.5],[-46.5,-22.5],[-46.5,-22.5]]]}`))), "name")
	if err != nil {
		t.Fatal(err)
	}
	again, err := Drawn(clean.File)
	if err != nil || string(again.File) != string(clean.File) || again.Count() != 2 {
		t.Fatalf("a drawing is not the same after a trip: %v\n%s\n%s", err, clean.File, again.File)
	}
	const at = `"at":[1000,47000,-1000,-22000]`
	more, err := Drawn([]byte(`{"view":"0 0 1000 1000",` + at + `,"script":"alert(1)","places":[["x\"onload","A","M0 0l5 5 5 0z"]]}`))
	if err != nil || strings.Contains(string(more.File), "onload") || strings.Contains(string(more.File), "alert") {
		t.Errorf("got %v %s", err, more.File)
	}
	for name, file := range map[string]string{
		"not a drawing":     `[]`,
		"no place":          `{"view":"0 0 1000 1000",` + at + `,"places":[]}`,
		"no name":           `{"view":"0 0 1000 1000",` + at + `,"places":[["a"," ","M0 0l5 5 5 0z"]]}`,
		"a short place":     `{"view":"0 0 1000 1000",` + at + `,"places":[["a"]]}`,
		"something else":    `{"view":"0 0 1000 1000",` + at + `,"places":[["a","A","M0 0l5 5 5 0z\"/><script>"]]}`,
		"a huge view":       `{"view":"0 0 1e30 1000",` + at + `,"places":[["a","A","M0 0l5 5 5 0z"]]}`,
		"a place of no use": `{"view":"0 0 1000 1000","at":[0,0,0,0],"places":[["a","A","M0 0l5 5 5 0z"]]}`,
	} {
		if _, err := Drawn([]byte(file)); err == nil {
			t.Errorf("%s was taken", name)
		}
	}
}

func TestCleanRefuses(t *testing.T) {
	many := strings.TrimSuffix(strings.Repeat(feature(`{"a":"x"}`, square)+",", MaxShapes+1), ",")
	for reason, sent := range map[string]string{
		"type":       `{"type":"Topology"}`,
		"count":      geo(),
		"name":       geo(feature(`{"b":"x"}`, square)),
		"shape":      geo(feature(`{"a":"x"}`, `{"type":"Point","coordinates":[1,2]}`)),
		"projection": geo(feature(`{"a":"x"}`, `{"type":"Polygon","coordinates":[[[330000,7390000],[330100,7390000],[330100,7390100]]]}`)),
	} {
		if _, err := Clean([]byte(sent), "a"); !strings.Contains(detail(err), reason) {
			t.Errorf("%s: got %v", reason, err)
		}
	}
	for name, sent := range map[string]string{
		"no JSON": "<svg>", "too many": geo(many), "nothing in it": geo(feature(`{"a":"x"}`, `{"type":"Polygon","coordinates":[]}`)),
		"a text for a point": geo(feature(`{"a":"x"}`, `{"type":"Polygon","coordinates":[[["1","2"]]]}`)),
		"a dot":              geo(feature(`{"a":"x"}`, `{"type":"Polygon","coordinates":[[[1,2],[1,2],[1,2]]]}`)),
		"a deep nest":        `{"type":"FeatureCollection","features":` + strings.Repeat("[", 50_000),
	} {
		if _, err := Clean([]byte(sent), "a"); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func detail(err error) string {
	wrong, _ := errors.AsType[*failure.Error](err)
	if wrong == nil {
		return ""
	}

	return fmt.Sprint(wrong.Details)
}

func TestPostalCodes(t *testing.T) {
	postal, err := ReadPostal(strings.NewReader("\ufeffcep,lat,lng\n01001-000,-23.55,-46.63\n1002000;-23.54;-46.64\n\"01002001\",-23.56,-46.62\n"))
	if err != nil {
		t.Fatal(err)
	}
	for written, want := range map[string]float64{"01001000": -23.55, "01001-000": -23.55, "1001000": -23.55, "01001-999": -23.55, "01002-900": -23.55, "20000-000": 0, "x": 0, "": 0} {
		if latitude, _, isKnown := postal.Find(written); math.Abs(latitude-want) > .001 || isKnown != (want != 0) {
			t.Errorf("%q is at %f", written, latitude)
		}
	}
	if _, err := ReadPostal(strings.NewReader("cep,lat,lng\n01001000,here,there")); err == nil || !strings.Contains(err.Error(), "line 2") {
		t.Errorf("got %v", err)
	}
	if postal, err := OpenPostal(""); postal != nil || err != nil {
		t.Errorf("without a file: %v, %v", postal, err)
	}
}

func TestEveryMunicipalityIsThere(t *testing.T) {
	count := 0
	for _, state := range States {
		region := Of(state.UF)
		codes := map[string]bool{}
		for _, one := range region.names {
			codes[one.Code] = true
			if one.Code[:2] != state.Code {
				t.Errorf("%s is in %s", one.Name, state.UF)
			}
		}
		delete(region.names, "")
		// Three ways for each one, so no two have the same name.
		if len(region.names) != 3*len(codes) {
			t.Errorf("%s has %d ways to say %d places", state.UF, len(region.names), len(codes))
		}
		count += len(codes)
	}
	if count != 5571 {
		t.Errorf("there are %d municipalities", count)
	}
}
