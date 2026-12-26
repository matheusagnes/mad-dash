package places

import "testing"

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
		if one, _ := paulista.Find("SP", written); one.Code != want {
			t.Errorf("the municipality %q is %q", written, one.Code)
		}
	}
	if Of("XX") != nil || Of("") != nil {
		t.Error("there is a region that is not a state")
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
