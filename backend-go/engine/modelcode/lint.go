package modelcode

// Report is what can be said of a set of files without a database, as in the check of a
// pull request: not whether their connections and folders exist.
type Report struct {
	OK       bool      `json:"ok"` // no file is refused; notices do not count
	Models   int       `json:"models"`
	Errors   int       `json:"errors"`
	Warnings int       `json:"warnings"`
	Findings []Finding `json:"findings"`
}

type Finding struct {
	Severity string `json:"severity"` // "error" or "warning"
	File     string `json:"file,omitzero"`
	Model    string `json:"model,omitzero"`
	Notice
}

// Lint checks the files for a database, or for any of them when engine is empty.
func Lint(files Files, engine string) (*Report, error) {
	items, notices := read(files)
	report := &Report{Models: len(items)}
	for _, it := range items {
		err := it.err
		if err == nil {
			err = it.file.Check(engine)
		}
		if err != nil {
			problem, err := problemOf(err)
			if err != nil {
				return nil, err
			}
			report.Findings = append(report.Findings, Finding{"error", it.path, it.model, *problem})
		}
	}
	for _, notice := range notices {
		severity := "warning"
		if notice.Code == "no_models" {
			severity = "error"
		}
		report.Findings = append(report.Findings, Finding{Severity: severity, Notice: notice})
	}

	for _, finding := range report.Findings {
		if finding.Severity == "error" {
			report.Errors++
		} else {
			report.Warnings++
		}
	}
	report.OK = report.Errors == 0

	return report, nil
}
