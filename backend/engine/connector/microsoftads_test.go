package connector

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"app/engine/ordered"
)

func packed(t *testing.T, text string) []byte {
	t.Helper()
	var file bytes.Buffer
	archive := zip.NewWriter(&file)
	part, err := archive.Create("report.csv")
	if err == nil {
		_, err = part.Write([]byte(text))
	}
	if err == nil {
		err = archive.Close()
	}
	if err != nil {
		t.Fatal(err)
	}

	return file.Bytes()
}

func TestMicrosoftAds(t *testing.T) {
	polls, report, status := 0, "", "Success"
	var f *fake
	f = serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/file.zip" {
			if r.Header.Get("Authorization") != "" || r.Header.Get("Developertoken") != "" {
				t.Error("the credential went with the download")
			}
			_, _ = w.Write(packed(t, report))

			return
		}
		if r.Header.Get("Authorization") != "Bearer "+secret || r.Header.Get("Developertoken") != "d3v" {
			w.WriteHeader(http.StatusUnauthorized)
			fmt.Fprint(w, `{"TrackingId": "x", "Errors": [{"Code": 109, "ErrorCode": "AuthenticationTokenExpired", "Message": "no"}]}`)

			return
		}
		text, _ := io.ReadAll(r.Body)
		switch sent, _ := ordered.Decode(text); r.URL.Path {
		case "/customers/User/Query":
			fmt.Fprint(w, `{"User": {"Id": "42", "UserName": "ana@loja.example"}}`)
		case "/customers/Accounts/Search":
			fmt.Fprint(w, `{"Accounts": [{"Id": "7", "Name": "Loja", "CurrencyCode": "BRL", "ParentCustomerId": "70"}]}`)
		case "/reports/Submit":
			if r.Header.Get("Customeraccountid") != "7" || r.Header.Get("Customerid") != "70" {
				t.Error(r.Header)
			}
			asked := At(sent, "ReportRequest")
			if plain(At(asked, "Time.CustomDateRangeEnd.Day")) != "10" || plain(At(asked, "Scope.AccountIds.0")) != "7" {
				t.Error(asked)
			}
			fmt.Fprint(w, `{"ReportRequestId": "r1"}`)
		case "/reports/Poll":
			polls++
			if polls == 1 {
				fmt.Fprint(w, `{"ReportRequestStatus": {"ReportDownloadUrl": null, "Status": "Pending"}}`)
			} else if report == "" {
				fmt.Fprintf(w, `{"ReportRequestStatus": {"ReportDownloadUrl": null, "Status": %q}}`, status)
			} else {
				fmt.Fprintf(w, `{"ReportRequestStatus": {"ReportDownloadUrl": %q, "Status": %q}}`, f.URL+"/file.zip?sig=1", status)
			}
		}
	})
	s := f.of()
	s.App = map[string]string{"developerToken": "d3v"}
	s.Sleep = func(context.Context, time.Duration) error { return nil }
	s.Bases = map[string]string{microsoftCustomers: f.URL + "/customers", microsoftReports: f.URL + "/reports"}
	s.Lock(microsoftAds{}.Spec())
	accounts, err := microsoftAds{}.Accounts(t.Context(), s)
	if err != nil || len(accounts) != 1 || accounts[0].Details["customer"] != "70" {
		t.Fatal(accounts, err)
	}
	columns := []string{"date", "campaign_id", "campaign", "spend", "clicks", "conversions"}
	report = "\ufeff\"2026-01-05\",\"9\",\"Natal, Bing\",\"12.34\",\"40\",\"2.50\",\"100\"\r\n\"2026-01-06\",\"9\",\"Natal, Bing\",\"0.00\",\"0\",\"\",\"0\"\r\n"
	rows, _, err := readTable(t, microsoftAds{}, s, &accounts[0], "by_campaign", columns...)
	equal(t, rows, err, "2026-01-05 9 Natal, Bing 12.34 40 2.5", "2026-01-06 9 Natal, Bing 0 0 <nil>")

	report = "\"only\",\"two\"\r\n"
	if _, _, err = readTable(t, microsoftAds{}, s, &accounts[0], "by_campaign", columns...); !Is(err, Unexpected) {
		t.Error(err)
	}
	report = ""
	rows, _, err = readTable(t, microsoftAds{}, s, &accounts[0], "by_campaign", columns...)
	equal(t, rows, err)
	status = "Error"
	if _, _, err = readTable(t, microsoftAds{}, s, &accounts[0], "by_campaign", columns...); !Is(err, Unavailable) {
		t.Error(err)
	}
	s.Token = "old"
	if _, err := (microsoftAds{}).Check(t.Context(), s); !Is(err, Unauthorized) || strings.Contains(err.Error(), "old") {
		t.Error(err)
	}
}
