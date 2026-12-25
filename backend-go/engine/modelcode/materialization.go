package modelcode

import (
	"go.yaml.in/yaml/v4"

	"app/engine/phpjson"
	"app/engine/timezone"
)

// Materialization is what somebody chose about the copy of a model. What the last run did
// is not in a file: it belongs to one database.
type Materialization struct {
	Mode     string   `json:"mode"` // always "table"
	Schedule Schedule `json:"schedule"`
}

type Schedule struct {
	Kind     string `json:"kind"`
	Hour     int    `json:"hour"`
	Weekday  *int   `json:"weekday"`  // 0 is Sunday; only of a weekly one
	Monthday *int   `json:"monthday"` // up to 28, which every month has; only of a monthly one
	Timezone string `json:"timezone"`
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
	var written *phpjson.Map
	if value, _ := object.Get("schedule"); value != nil {
		if written, err = asMapping(value, at+".schedule"); err != nil {
			return nil, err
		}
		if written, err = rename(written, scheduleKeys, at+".schedule"); err != nil {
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
	if written == nil {
		return nil, refuse("A schedule is required.", "field", "schedule")
	}

	schedule := Schedule{Timezone: "UTC"}
	kind, _ := written.Get("kind")
	switch schedule.Kind, _ = kind.(string); schedule.Kind {
	case "daily", "weekly", "monthly":
	default:
		return nil, refuse("The schedule kind must be one of: daily, weekly, monthly.", "field", "schedule.kind")
	}
	hour := between(written, "hour", 0, 23)
	if hour == nil {
		return nil, refuse("The schedule hour must be between 0 and 23.", "field", "schedule.hour")
	}
	schedule.Hour = *hour
	if schedule.Kind == "weekly" {
		if schedule.Weekday = between(written, "weekday", 0, 6); schedule.Weekday == nil {
			return nil, refuse("A weekly schedule needs a weekday between 0 (Sunday) and 6.", "field", "schedule.weekday")
		}
	}
	if schedule.Kind == "monthly" {
		if schedule.Monthday = between(written, "monthday", 1, 28); schedule.Monthday == nil {
			return nil, refuse("A monthly schedule needs a day of the month between 1 and 28.", "field", "schedule.monthday")
		}
	}
	if zone, _ := written.Get("timezone"); zone != nil {
		if schedule.Timezone, _ = zone.(string); !timezone.Valid(schedule.Timezone) {
			return nil, refuse("The schedule timezone must be a valid IANA identifier.", "field", "schedule.timezone")
		}
	}

	return &Materialization{Mode: "table", Schedule: schedule}, nil
}

func between(object *phpjson.Map, name string, low, high int64) *int {
	value, _ := object.Get(name)
	n, ok := value.(int64)
	if !ok || n < low || n > high {
		return nil
	}

	return new(int(n))
}

func (m *Materialization) node() *yaml.Node {
	if m == nil {
		return nil
	}
	schedule := []any{"kind", m.Schedule.Kind, "hour", m.Schedule.Hour}
	if m.Schedule.Weekday != nil {
		schedule = append(schedule, "weekday", *m.Schedule.Weekday)
	}
	if m.Schedule.Monthday != nil {
		schedule = append(schedule, "monthday", *m.Schedule.Monthday)
	}

	return mapping("mode", m.Mode, "schedule", mapping(append(schedule, "timezone", m.Schedule.Timezone)...))
}
