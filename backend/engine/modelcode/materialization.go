package modelcode

import (
	"errors"

	"go.yaml.in/yaml/v4"

	"app/engine/schedule"
)

// Materialization is what somebody chose about the copy of a model. What the last run did
// is not in a file: it belongs to one database.
type Materialization struct {
	Mode     string            `json:"mode"` // always "table"
	Schedule schedule.Schedule `json:"schedule"`
}

func readMaterialization(value any, path string) (*Materialization, error) {
	if value == nil {
		return nil, nil
	}
	at := path + ".materialization"
	object, err := asMapping(value, at)
	if err != nil {
		return nil, err
	}
	if object, err = rename(object, materializationKeys, at); err != nil {
		return nil, err
	}
	when, _ := object.Get("schedule")
	if when != nil {
		written, err := asMapping(when, at+".schedule")
		if err != nil {
			return nil, err
		}
		if when, err = rename(written, scheduleKeys, at+".schedule"); err != nil {
			return nil, err
		}
	}

	switch mode, _ := object.Get("mode"); mode {
	case "off":
		return nil, nil
	case "table":
	default:
		return nil, refuse("Materialization mode must be one of: off, table.", "field", "mode")
	}
	chosen, err := schedule.Parse(when)
	if wrong, ok := errors.AsType[*schedule.Invalid](err); ok {
		return nil, refuse(wrong.Message, "field", wrong.In("schedule"))
	}

	return &Materialization{Mode: "table", Schedule: chosen}, err
}

func (m *Materialization) node() *yaml.Node {
	if m == nil {
		return nil
	}
	when := []any{"kind", string(m.Schedule.Kind), "hour", m.Schedule.Hour}
	if m.Schedule.Weekday != nil {
		when = append(when, "weekday", int(*m.Schedule.Weekday))
	}
	if m.Schedule.Monthday != nil {
		when = append(when, "monthday", *m.Schedule.Monthday)
	}

	return mapping("mode", m.Mode, "schedule", mapping(append(when, "timezone", m.Schedule.Timezone)...))
}
