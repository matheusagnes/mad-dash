package connector

import (
	"fmt"
	"net/http"
	"testing"
)

func TestLocalServices(t *testing.T) {
	var asked []string
	f := withToken(t, func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, plain(body(t, r)["query"]))
		fmt.Fprint(w, `{"results": [{"campaign": {"name": "Encanador"}, "localServicesLead": {"id": "5", "creationDateTime": "2026-01-05 23:15:00", "leadType": "PHONE_CALL", "leadCharged": true,
			"contactDetails": {"consumerName": "Ana", "phoneNumber": "+55"}}}]}`)
	})
	s := f.of(googleAdsAPI)
	account := &Account{ID: "111", Timezone: "America/Sao_Paulo", Details: map[string]string{"login": "900"}}
	rows, _, err := readTable(t, localServices{}, s, account, "leads", "date", "lead_id", "lead_type", "is_charged", "campaign", "contact_name", "contact_phone")
	equal(t, rows, err, "2026-01-05 5 PHONE_CALL true Encanador Ana +55")
	if want := "SELECT local_services_lead.creation_date_time, local_services_lead.id, local_services_lead.lead_type, local_services_lead.lead_charged, campaign.name, " +
		"local_services_lead.contact_details FROM local_services_lead WHERE local_services_lead.creation_date_time >= '2026-01-05 00:00:00' AND " +
		"local_services_lead.creation_date_time < '2026-01-11 00:00:00'"; asked[0] != want {
		t.Error(asked[0])
	}
}
