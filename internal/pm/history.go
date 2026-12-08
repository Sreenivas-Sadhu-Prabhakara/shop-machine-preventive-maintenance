package pm

import (
	"encoding/csv"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
)

// Entry kinds on a machine history card.
const (
	EntryPM          = "PM"
	EntryCalibration = "Calibration"
	EntryBreakdown   = "Breakdown"
)

// HistoryEntry is one line of a machine's maintenance history: a completed
// PM or calibration, or a breakdown. This is the documented information an
// auditor asks to see.
type HistoryEntry struct {
	ID         string   `json:"id"`
	When       string   `json:"when"` // date of a PM, time a breakdown started
	Kind       string   `json:"kind"`
	AssetID    string   `json:"assetId"`
	AssetTag   string   `json:"assetTag"`
	AssetName  string   `json:"assetName"`
	Title      string   `json:"title"`
	Detail     string   `json:"detail"`
	MeterHours *float64 `json:"meterHours,omitempty"`
	By         string   `json:"by"`
	Hours      float64  `json:"hours"` // time taken (PM) or downtime (breakdown); 0 if unknown or still down
	Outcome    string   `json:"outcome"`
}

// History lists every PM, calibration and breakdown for one machine, or
// for all of them when assetID is empty, newest first.
func (r *Register) History(assetID string) []HistoryEntry {
	out := []HistoryEntry{}
	for _, rec := range r.Records {
		if assetID != "" && rec.AssetID != assetID {
			continue
		}
		a, _ := r.Asset(rec.AssetID)
		e := HistoryEntry{
			ID: rec.ID, When: rec.DoneOn, Kind: EntryPM, AssetID: a.ID, AssetTag: a.Tag, AssetName: a.Name,
			Title: rec.Title, MeterHours: rec.MeterHours, By: rec.DoneBy,
			Hours: round2(float64(rec.DurationMin) / 60),
		}
		if rec.Calibration {
			e.Kind = EntryCalibration
		}
		var parts []string
		for _, it := range rec.Items {
			if it.Result == ResultFault {
				parts = append(parts, "FAULT "+it.Item+": "+it.Note)
			}
		}
		if rec.CertificateRef != "" {
			parts = append(parts, "certificate "+rec.CertificateRef)
		}
		if rec.Notes != "" {
			parts = append(parts, rec.Notes)
		}
		e.Detail = strings.Join(parts, "; ")
		checked := 0
		for _, it := range rec.Items {
			if it.Result != ResultNA {
				checked++
			}
		}
		timing := "on time"
		if !rec.OnTime {
			timing = "late"
			if rec.DueOn != "" {
				timing += " (due " + rec.DueOn + ")"
			} else if rec.DueHours != nil {
				timing += fmt.Sprintf(" (due at %.1f h)", *rec.DueHours)
			}
		}
		e.Outcome = fmt.Sprintf("%s; %d of %d checks done, %d fault(s)", timing, checked, len(rec.Items), rec.Faults)
		out = append(out, e)
	}
	for _, b := range r.Breakdowns {
		if assetID != "" && b.AssetID != assetID {
			continue
		}
		a, _ := r.Asset(b.AssetID)
		e := HistoryEntry{
			ID: b.ID, When: b.FailedAt, Kind: EntryBreakdown, AssetID: a.ID, AssetTag: a.Tag, AssetName: a.Name,
			Title: b.Symptom, MeterHours: b.MeterHours, By: b.By, Outcome: "still down",
		}
		var parts []string
		if b.Cause != "" {
			parts = append(parts, "cause: "+b.Cause)
		}
		if b.Action != "" {
			parts = append(parts, "action: "+b.Action)
		}
		e.Detail = strings.Join(parts, "; ")
		if b.RestoredAt != "" {
			failed, err1 := ParseStamp(b.FailedAt)
			restored, err2 := ParseStamp(b.RestoredAt)
			if err1 == nil && err2 == nil {
				e.Hours = round2(restored.Sub(failed).Hours())
			}
			e.Outcome = "restored " + b.RestoredAt
		}
		out = append(out, e)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].When > out[j].When })
	return out
}

// WriteHistoryCSV writes history entries as a spreadsheet.
func WriteHistoryCSV(w io.Writer, entries []HistoryEntry) error {
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"date", "type", "asset_tag", "asset_name", "work", "details", "meter_hours", "by", "hours", "outcome"})
	for _, e := range entries {
		meter := ""
		if e.MeterHours != nil {
			meter = strconv.FormatFloat(*e.MeterHours, 'f', 1, 64)
		}
		hours := ""
		if e.Hours > 0 {
			hours = strconv.FormatFloat(e.Hours, 'f', 2, 64)
		}
		_ = cw.Write(csvSafe(e.When, e.Kind, e.AssetTag, e.AssetName, e.Title, e.Detail, meter, e.By, hours, e.Outcome))
	}
	cw.Flush()
	return cw.Error()
}

// WriteAssetsCSV writes the asset register as a spreadsheet.
func WriteAssetsCSV(w io.Writer, r *Register) error {
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"asset_tag", "name", "kind", "make", "model", "serial", "location", "installed_on", "critical", "retired", "pm_plans", "meter_hours", "meter_read_on"})
	for _, a := range r.Assets {
		plans := []string{}
		for _, p := range r.Plans {
			if p.AssetID == a.ID {
				plans = append(plans, p.Title+" ("+describeInterval(p)+")")
			}
		}
		meter, on := "", ""
		if h, d, ok := r.MeterOn(a.ID, "9999-12-31"); ok {
			meter, on = strconv.FormatFloat(h, 'f', 1, 64), d
		}
		_ = cw.Write(csvSafe(a.Tag, a.Name, a.Kind, a.Make, a.Model, a.Serial, a.Location, a.InstalledOn,
			yesNo(a.Critical), yesNo(a.Retired), strings.Join(plans, "; "), meter, on))
	}
	cw.Flush()
	return cw.Error()
}

func describeInterval(p Plan) string {
	var parts []string
	if p.IntervalDays > 0 {
		parts = append(parts, fmt.Sprintf("every %d days", p.IntervalDays))
	}
	if p.IntervalHours > 0 {
		parts = append(parts, fmt.Sprintf("every %s running hours", strconv.FormatFloat(p.IntervalHours, 'f', -1, 64)))
	}
	return strings.Join(parts, " or ")
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

// csvSafe stops a cell that starts with =, +, - or @ being run as a formula
// when the file is opened in a spreadsheet.
func csvSafe(cells ...string) []string {
	for i, c := range cells {
		if c != "" && strings.ContainsRune("=+-@\t\r", rune(c[0])) {
			if _, err := strconv.ParseFloat(c, 64); err != nil {
				cells[i] = "'" + c
			}
		}
	}
	return cells
}
