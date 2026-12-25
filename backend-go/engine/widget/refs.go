package widget

// Refs are the names of the fields and the metrics of the model that the spec uses, each of
// them once.
func (s *Spec) Refs() []string {
	var refs []string
	seen := map[string]bool{}
	add := func(name string) {
		if name != "" && !seen[name] {
			seen[name] = true
			refs = append(refs, name)
		}
	}
	if s.Query != nil {
		for _, dimension := range s.Query.Dimensions {
			add(dimension.Field)
		}
		for _, metric := range s.Query.Metrics {
			add(metric)
		}
		for _, filter := range s.Query.Filters {
			add(filter.Field)
		}
		for _, order := range s.Query.OrderBy {
			add(order.Ref)
		}
	}
	if s.Goal != nil {
		add(s.Goal.Field)
	}
	if s.Pivot != nil {
		for _, dimension := range s.Pivot.Rows {
			add(dimension.Field)
		}
		for _, dimension := range s.Pivot.Columns {
			add(dimension.Field)
		}
		for _, value := range s.Pivot.Values {
			add(value.Metric)
		}
		for _, filter := range s.Pivot.Filters {
			add(filter.Field)
		}
	}

	return refs
}
