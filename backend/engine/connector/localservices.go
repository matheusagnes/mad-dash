package connector

import "context"

// localServices reads the leads of the ads that charge for each one. They are in the accounts of
// Google Ads, by the same permission and the same requests.
type localServices struct{ googleAds }

func (l localServices) Spec() *Spec {
	spec := l.googleAds.Spec()
	spec.Name, spec.Title = "local_services", "Google Local Services"
	spec.Docs = "https://developers.google.com/google-ads/api/docs/campaigns/local-service-campaigns"

	return spec
}

func (l localServices) Tables(account *Account) ([]Table, error) {
	tables, err := l.googleAds.Tables(account)
	if err != nil {
		return nil, err
	}
	campaigns := tables[1] // what they cost by campaign
	campaigns.Columns = campaigns.Columns[:len(campaigns.Columns)-2]
	text := func(name, from string) Column { return Column{Name: name, Type: Text, From: from} }

	return []Table{{
		// Google judges a lead, and gives the money back, for some weeks.
		Name: "leads", Mode: Window, Date: "date", Key: []string{"lead_id"}, Again: 60, History: 395, Part: 30, Columns: []Column{
			{Name: "date", Type: Date, From: "localServicesLead.creationDateTime"}, text("lead_id", "localServicesLead.id"),
			text("lead_type", "localServicesLead.leadType"), text("lead_status", "localServicesLead.leadStatus"),
			{Name: "is_charged", Type: Boolean, From: "localServicesLead.leadCharged"}, text("credit", "localServicesLead.creditDetails.creditState"),
			text("category", "localServicesLead.categoryId"), text("service", "localServicesLead.serviceId"), text("campaign", "campaign.name"),
			{Name: "contact_name", Type: Text, From: "localServicesLead.contactDetails.consumerName", Personal: true},
			{Name: "contact_phone", Type: Text, From: "localServicesLead.contactDetails.phoneNumber", Personal: true},
		},
	}, campaigns}, nil
}

func (l localServices) Read(ctx context.Context, s *Session, r *Request, row func([]any) error) (*Next, error) {
	if r.Table.Name == "leads" {
		return l.rows(ctx, s, r, "local_services_lead", "local_services_lead.creation_date_time >= '"+Day(r.Since)+" 00:00:00' AND "+
			"local_services_lead.creation_date_time < '"+Day(r.Until)+" 00:00:00'", row)
	}

	return l.rows(ctx, s, r, "campaign", "campaign.advertising_channel_type = 'LOCAL_SERVICES' AND segments.date BETWEEN '"+
		Day(r.Since)+"' AND '"+Day(r.Until.AddDate(0, 0, -1))+"'", row)
}
