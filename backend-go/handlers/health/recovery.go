package health

import (
	"encoding/json/v2"
	"io"
	"os"
	"regexp"
	"time"

	"app/services"
)

type recovery struct {
	State       string  `json:"state"` // recent, stale, unknown or not_configured
	CreatedAt   *string `json:"createdAt"`
	CheckedAt   *string `json:"checkedAt"`
	MaxAgeHours int     `json:"maxAgeHours"`
	Drill       drill   `json:"drill"`
}

type drill struct {
	State       string  `json:"state"` // passed, failed, stale or unknown
	FinishedAt  *string `json:"finishedAt"`
	MaxAgeHours int     `json:"maxAgeHours"`
}

// report is what deploy/recovery.py writes of the last backup, and of the last time
// somebody tried to restore one.
type report struct {
	Format    int      `json:"format"`
	Manifest  string   `json:"backup_manifest_sha256"`
	CreatedAt *instant `json:"backup_created_at"`
	CheckedAt *instant `json:"checked_at"`
	Drill     *struct {
		Passed     *bool    `json:"passed"`
		FinishedAt *instant `json:"finished_at"`
	} `json:"drill"`
}

type instant struct{ time.Time }

func (i *instant) UnmarshalText(text []byte) (err error) {
	i.Time, err = time.Parse("2006-01-02T15:04:05Z", string(text))

	return err
}

func (i *instant) text() *string { return new(i.Format("2006-01-02T15:04:05Z")) }

var digest = regexp.MustCompile(`\A[a-f0-9]{64}\z`)

const largestReport = 8 << 10

// recoveryOf never takes a report that it does not understand for a good one, and never
// says what is wrong with it: that would tell about the files of the server.
func recoveryOf(settings services.RecoverySettings, now time.Time) recovery {
	unknown := recovery{
		State: "unknown", MaxAgeHours: settings.BackupHours,
		Drill: drill{State: "unknown", MaxAgeHours: settings.DrillHours},
	}
	if settings.File == "" {
		unknown.State = "not_configured"

		return unknown
	}
	written, ok := readReport(settings.File)
	if !ok || written.Format != 1 || !digest.MatchString(written.Manifest) || written.CreatedAt == nil || written.CheckedAt == nil ||
		written.CreatedAt.After(written.CheckedAt.Time) || written.CheckedAt.After(now) {
		return unknown
	}
	shown := unknown
	if d := written.Drill; d != nil {
		if d.Passed == nil || d.FinishedAt == nil || d.FinishedAt.Before(written.CreatedAt.Time) || d.FinishedAt.After(written.CheckedAt.Time) {
			return unknown
		}
		shown.Drill.FinishedAt = d.FinishedAt.text()
		switch {
		case !*d.Passed:
			shown.Drill.State = "failed"
		case now.Sub(d.FinishedAt.Time) > time.Duration(settings.DrillHours)*time.Hour:
			shown.Drill.State = "stale"
		default:
			shown.Drill.State = "passed"
		}
	}
	shown.CreatedAt, shown.CheckedAt, shown.State = written.CreatedAt.text(), written.CheckedAt.text(), "recent"
	if now.Sub(written.CreatedAt.Time) > time.Duration(settings.BackupHours)*time.Hour {
		shown.State = "stale"
	}

	return shown
}

func readReport(path string) (*report, bool) {
	if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
		return nil, false
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, false
	}
	defer file.Close()
	text, err := io.ReadAll(io.LimitReader(file, largestReport+1))
	if err != nil || len(text) > largestReport {
		return nil, false
	}
	written := &report{}

	return written, json.Unmarshal(text, written) == nil
}
