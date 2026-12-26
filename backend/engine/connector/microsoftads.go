package connector

import (
	"archive/zip"
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/csv"
	"errors"
	"io"
	"net/http"
	"slices"
	"time"

	"app/engine/ordered"
)

const (
	microsoftCustomers = "https://clientcenter.api.bingads.microsoft.com/CustomerManagement/v13"
	microsoftReports   = "https://reporting.api.bingads.microsoft.com/Reporting/v13/GenerateReport"
	microsoftLogin     = "https://login.microsoftonline.com/common/oauth2/v2.0"
)

// microsoftAds reads the campaigns of an account. The service answers with a file, which it takes a
// moment to make.
type microsoftAds struct{}

func (microsoftAds) Spec() *Spec {
	return &Spec{
		Name: "microsoft_ads", Title: "Microsoft Ads", Category: Ads, Version: "v13",
		Docs: "https://learn.microsoft.com/en-us/advertising/reporting-service/submitgeneratereport",
		Auth: Auth{OAuth: &OAuth{
			App: "microsoft_ads", Authorize: microsoftLogin + "/authorize", Token: microsoftLogin + "/token", PKCE: true,
			AppFields: []Field{{Name: "developerToken", Secret: true}},
			// There is no permission only to read:
			// https://learn.microsoft.com/en-us/advertising/guides/authentication-oauth-consent
			Scopes: []string{"https://ads.microsoft.com/msads.manage", "offline_access"}, WritesToo: true,
		}, Asks: []Ask{
			{http.MethodPost, microsoftCustomers, "/User/Query"}, {http.MethodPost, microsoftCustomers, "/Accounts/Search"},
			{http.MethodPost, microsoftReports, "/Submit"}, {http.MethodPost, microsoftReports, "/Poll"},
		}},
		Limits: []Limit{{Requests: 60, Per: time.Minute}}, Hours: 3,
	}
}

func microsoftCall(s *Session, address string, body map[string]any, account *Account) *Call {
	call := &Call{URL: address, JSON: body, Judge: judgeMicrosoft, Header: http.Header{}, Sign: func(r *http.Request) {
		s.Bearer(r)
		r.Header.Set("DeveloperToken", s.App["developerToken"])
	}}
	if account != nil {
		call.Header.Set("CustomerAccountId", account.ID)
		call.Header.Set("CustomerId", account.Details["customer"])
	}

	return call
}

// judgeMicrosoft reads the codes: https://learn.microsoft.com/en-us/advertising/guides/operation-error-codes
func judgeMicrosoft(answer *Answer) error {
	err := judge(answer)
	failure, ok := errors.AsType[*Failure](err)
	if !ok {
		return err
	}
	decoded, _ := ordered.Decode(answer.Body)
	for _, list := range []string{"Errors", "OperationErrors", "BatchErrors"} {
		code := At(decoded, list+".0.Code")
		if code == nil {
			continue
		}
		failure.Reason = cmp.Or(reason(At(decoded, list+".0.ErrorCode")), plain(code))
		switch plain(code) {
		case "105", "109":
			failure.Code = Unauthorized
		case "106":
			failure.Code = Forbidden
		case "117", "207":
			failure.Code, failure.After = Limited, time.Minute
		}
	}

	return failure
}

func (microsoftAds) Check(ctx context.Context, s *Session) (*Identity, error) {
	answer, err := s.Ask(ctx, microsoftCall(s, s.Base(microsoftCustomers)+"/User/Query", map[string]any{"UserId": nil}, nil))
	if err != nil {
		return nil, err
	}
	id := plain(At(answer, "User.Id"))
	if id == "" {
		return nil, fail(Unexpected, "user")
	}

	return &Identity{ID: id, Name: plain(At(answer, "User.UserName"))}, nil
}

func (m microsoftAds) Accounts(ctx context.Context, s *Session) ([]Account, error) {
	who, err := m.Check(ctx, s)
	if err != nil {
		return nil, err
	}
	const size = 100
	var accounts []Account
	for page := 0; ; page++ {
		answer, err := s.Ask(ctx, microsoftCall(s, s.Base(microsoftCustomers)+"/Accounts/Search", map[string]any{
			"Predicates": []any{map[string]string{"Field": "UserId", "Operator": "Equals", "Value": who.ID}},
			"PageInfo":   map[string]int{"Index": page, "Size": size},
		}, nil))
		if err != nil {
			return nil, err
		}
		found, _ := List(answer, "Accounts")
		for _, one := range found {
			accounts = append(accounts, Account{
				ID: plain(At(one, "Id")), Name: plain(At(one, "Name")), Currency: plain(At(one, "CurrencyCode")),
				Details: map[string]string{"customer": plain(At(one, "ParentCustomerId"))},
			})
		}
		if len(found) < size {
			return accounts, nil
		}
	}
}

func (microsoftAds) Tables(*Account) ([]Table, error) {
	tables := adTables(Table{Again: 30, History: 395, Part: 30, Settles: 1}, "TimePeriod", "CampaignId", []Column{
		{Name: "spend", Type: Number, Money: true, From: "Spend"}, {Name: "impressions", Type: Integer, From: "Impressions"}, {Name: "clicks", Type: Integer, From: "Clicks"},
		{Name: "conversions", Type: Number, From: "ConversionsQualified"}, {Name: "conversion_value", Type: Number, Money: true, From: "Revenue"},
	}, nil)[:2]
	campaign := &tables[1]
	campaign.Column("campaign").From = "CampaignName"
	campaign.Columns = append(campaign.Columns, Column{Name: "status", Type: Text, From: "CampaignStatus"}, Column{Name: "channel", Type: Text, From: "CampaignType"})

	return tables, nil
}

func (m microsoftAds) Read(ctx context.Context, s *Session, r *Request, row func([]any) error) (*Next, error) {
	kind := "AccountPerformanceReportRequest"
	if r.Table.Name == "by_campaign" {
		kind = "CampaignPerformanceReportRequest"
	}
	names := make([]string, len(r.Columns))
	for i, column := range r.Columns {
		names[i] = column.From
	}
	if !slices.Contains(names, "Impressions") {
		names = append(names, "Impressions") // a report has to have a number
	}
	day := func(at time.Time) map[string]int {
		return map[string]int{"Year": at.Year(), "Month": int(at.Month()), "Day": at.Day()}
	}
	answer, err := s.Ask(ctx, microsoftCall(s, s.Base(microsoftReports)+"/Submit", map[string]any{"ReportRequest": map[string]any{
		"Type": kind, "ReportName": "mad-dash", "Format": "Csv", "FormatVersion": "2.0", "Aggregation": "Daily", "Columns": names,
		"ExcludeReportHeader": true, "ExcludeReportFooter": true, "ExcludeColumnHeaders": true, "ReturnOnlyCompleteData": false,
		"Scope": map[string]any{"AccountIds": []string{r.Account.ID}},
		"Time":  map[string]any{"CustomDateRangeStart": day(r.Since), "CustomDateRangeEnd": day(r.Until.AddDate(0, 0, -1))},
	}}, r.Account))
	if err != nil {
		return nil, err
	}
	address, err := m.report(ctx, s, r.Account, plain(At(answer, "ReportRequestId")))
	if err != nil || address == "" {
		return &Next{}, err
	}
	file, err := s.Do(ctx, &Call{URL: address, File: true})
	if err != nil {
		return nil, err
	}
	mapper := &Mapper{Columns: r.Columns, Zone: r.Account.Zone()}

	return &Next{}, linesOf(file.Body, func(line []string) error {
		if len(line) != len(names) {
			return fail(Unexpected, "columns")
		}
		cells, err := mapper.RowOf(func(c Column) any { return line[slices.Index(names, c.From)] })
		if err != nil {
			return err
		}

		return row(cells)
	})
}

// report waits for a file, and gives where it is, or nothing when there are no rows.
func (microsoftAds) report(ctx context.Context, s *Session, account *Account, id string) (string, error) {
	if id == "" {
		return "", fail(Unexpected, "report")
	}
	for wait := 2 * time.Second; wait <= time.Minute; wait = wait * 3 / 2 {
		answer, err := s.Ask(ctx, microsoftCall(s, s.Base(microsoftReports)+"/Poll", map[string]any{"ReportRequestId": id}, account))
		if err != nil {
			return "", err
		}
		switch plain(At(answer, "ReportRequestStatus.Status")) {
		case "Success":
			return plain(At(answer, "ReportRequestStatus.ReportDownloadUrl")), nil
		case "Pending":
		default:
			return "", fail(Unavailable, "report")
		}
		if err := s.sleep(ctx, wait); err != nil {
			return "", err
		}
	}

	return "", fail(Unavailable, "report")
}

// mostOfReport is how large a report may be once it is not compressed.
const mostOfReport = 256 << 20

// linesOf reads the only file that is inside of another.
func linesOf(packed []byte, each func([]string) error) error {
	archive, err := zip.NewReader(bytes.NewReader(packed), int64(len(packed)))
	if err != nil || len(archive.File) != 1 {
		return fail(Unexpected, "file")
	}
	file, err := archive.File[0].Open()
	if err != nil {
		return fail(Unexpected, "file")
	}
	defer file.Close()
	limited := &io.LimitedReader{R: file, N: mostOfReport}
	text := bufio.NewReader(limited)
	if mark, _ := text.Peek(3); string(mark) == "\ufeff" {
		_, _ = text.Discard(3)
	}
	lines := csv.NewReader(text)
	for {
		line, err := lines.Read()
		if limited.N <= 0 {
			return fail(TooLarge, "file")
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fail(Unexpected, "file")
		}
		if err := each(line); err != nil {
			return err
		}
	}
}
