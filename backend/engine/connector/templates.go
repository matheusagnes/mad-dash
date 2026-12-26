package connector

import "time"

// template is the connector of any API with what is known about one service already filled in. It
// is for the services that describe their API to customers only, or that give a few lists.
type template struct {
	rest
	spec Spec
}

func (t template) Spec() *Spec {
	spec := t.spec

	return &spec
}

// Sample is where one of the lists of a service is.
type Sample struct {
	Name    string // of the table, with a title in words.go
	Options map[string]any
}

// filled are the fields of an API with the values that a service is known to use.
func filled(values map[string]string) []Field {
	fields := keyed()
	for i := range fields {
		fields[i].Default = values[fields[i].Name]
	}

	return fields
}

// Magazord gives the address, the keys and the description of its API to its customers, and
// nothing in public.
var magazord = template{spec: Spec{
	Name: "magazord", Title: "Magazord", Category: Sales, Docs: "https://www.magazord.com.br",
	Auth: Auth{Fields: filled(map[string]string{"auth": BasicKey})}, Hours: 1,
	Limits: []Limit{{Requests: 60, Per: time.Minute}},
}}
