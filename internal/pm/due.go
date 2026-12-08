package pm

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
)

// Due statuses, worst first.
const (
	StatusOverdue = "overdue"
	StatusDueSoon = "due-soon"
	StatusNoMeter = "no-meter" // an hours-only plan on a machine with no meter reading yet
	StatusOK      = "ok"
)

var statusRank = map[string]int{StatusOverdue: 0, StatusDueSoon: 1, StatusNoMeter: 2, StatusOK: 3}

// DueRow is one plan on the due board.
type DueRow struct {
	PlanID      string `json:"planId"`
	AssetID     string `json:"assetId"`
	AssetTag    string `json:"assetTag"`
	AssetName   string `json:"assetName"`
	Title       string `json:"title"`
	Calibration bool   `json:"calibration"`
	Critical    bool   `json:"critical"`
	AssetDown   bool   `json:"assetDown"`
	Basis       string `json:"basis"` // days, hours, or both

	LastDoneOn    string   `json:"lastDoneOn"` // empty when never done: the plan's start is the baseline
	LastDoneHours *float64 `json:"lastDoneHours,omitempty"`

	DueOn    string `json:"dueOn,omitempty"`
	DaysLeft *int   `json:"daysLeft,omitempty"`

	DueHours       *float64 `json:"dueHours,omitempty"`
	MeterHours     *float64 `json:"meterHours,omitempty"` // read, or estimated forward from the last reading
	MeterOn        string   `json:"meterOn,omitempty"`    // date of the last actual reading
	MeterEstimated bool     `json:"meterEstimated"`
	HoursLeft      *float64 `json:"hoursLeft,omitempty"`
	ProjectedOn    string   `json:"projectedOn,omitempty"` // when the hours fall due at the recent run rate

	NextOn string `json:"nextOn,omitempty"` // the earlier of DueOn and ProjectedOn
	Status string `json:"status"`
	Reason string `json:"reason"`
}

// baseline is where a plan's interval is counted from: its last completion,
// or its start if it has never been done.
func (r *Register) baseline(p Plan) (on string, hours float64, done bool) {
	on, hours = p.StartOn, p.StartHours
	for _, rec := range r.Records {
		if rec.PlanID != p.ID || rec.DoneOn < on {
			continue
		}
		if done && rec.DoneOn == on && rec.MeterHours != nil && *rec.MeterHours < hours {
			continue
		}
		on, done = rec.DoneOn, true
		if rec.MeterHours != nil {
			hours = *rec.MeterHours
		}
	}
	return on, hours, done
}

// PlanDue works out one plan's position on asOf.
func (r *Register) PlanDue(p Plan, asOf string) DueRow {
	a, _ := r.Asset(p.AssetID)
	row := DueRow{
		PlanID: p.ID, AssetID: a.ID, AssetTag: a.Tag, AssetName: a.Name, Title: p.Title,
		Calibration: p.Calibration, Critical: a.Critical, AssetDown: r.isDown(a.ID),
		Status: StatusOK,
	}
	leadDays, leadHours := p.LeadDays, p.LeadHours
	if leadDays == 0 {
		leadDays = r.Settings.LeadDays
	}
	if leadHours == 0 {
		leadHours = r.Settings.LeadHours
	}
	baseOn, baseHours, done := r.baseline(p)
	if done {
		row.LastDoneOn = baseOn
		if p.IntervalHours > 0 {
			row.LastDoneHours = ptrF(baseHours)
		}
	}

	var reasons []string
	worsen := func(status, reason string) {
		if statusRank[status] < statusRank[row.Status] {
			row.Status = status
		}
		if reason != "" {
			reasons = append(reasons, reason)
		}
	}

	switch {
	case p.IntervalDays > 0 && p.IntervalHours > 0:
		row.Basis = "both"
	case p.IntervalHours > 0:
		row.Basis = "hours"
	default:
		row.Basis = "days"
	}

	if p.IntervalDays > 0 {
		row.DueOn = addDays(baseOn, p.IntervalDays)
		left := daysBetween(asOf, row.DueOn)
		row.DaysLeft = ptrI(left)
		row.NextOn = row.DueOn
		switch {
		case left < 0:
			worsen(StatusOverdue, fmt.Sprintf("%d days past the due date", -left))
		case left == 0:
			worsen(StatusDueSoon, "due today")
		case left <= leadDays:
			worsen(StatusDueSoon, fmt.Sprintf("due in %d days", left))
		}
	}

	if p.IntervalHours > 0 {
		due := round1(baseHours + p.IntervalHours)
		row.DueHours = ptrF(due)
		meter, meterOn, ok := r.MeterOn(a.ID, asOf)
		if !ok {
			if p.IntervalDays == 0 {
				worsen(StatusNoMeter, "no hour-meter reading logged yet")
			} else {
				reasons = append(reasons, "hours not checked: no meter reading yet")
			}
		} else {
			row.MeterOn = meterOn
			rate, hasRate := r.RunRate(a.ID, asOf)
			// A stale reading would hide an overdue PM, so carry the meter
			// forward at the recent run rate and say that it is an estimate.
			if hasRate && meterOn < asOf {
				meter += rate * float64(daysBetween(meterOn, asOf))
				row.MeterEstimated = true
			}
			meter = round1(meter)
			left := round1(due - meter)
			row.MeterHours, row.HoursLeft = ptrF(meter), ptrF(left)
			if hasRate && left > 0 {
				row.ProjectedOn = addDays(asOf, int(math.Ceil(left/rate)))
				if row.NextOn == "" || row.ProjectedOn < row.NextOn {
					row.NextOn = row.ProjectedOn
				}
			}
			est := ""
			if row.MeterEstimated {
				est = " (estimated from the run rate)"
			}
			switch {
			case left < 0:
				worsen(StatusOverdue, fmt.Sprintf("%.1f running hours past due%s", -left, est))
			case left <= leadHours:
				worsen(StatusDueSoon, fmt.Sprintf("%.1f running hours left%s", left, est))
			case row.ProjectedOn != "" && daysBetween(asOf, row.ProjectedOn) <= leadDays:
				worsen(StatusDueSoon, fmt.Sprintf("hours fall due about %s at the recent run rate", row.ProjectedOn))
			}
		}
	}
	if len(reasons) == 0 {
		reasons = append(reasons, "within its interval")
	}
	row.Reason = strings.Join(reasons, "; ")
	return row
}

// Board is every plan on an active machine, worst first: overdue, due soon,
// missing a meter reading, then fine; critical machines first within each,
// then by the date it next falls due.
func (r *Register) Board(asOf string) []DueRow {
	rows := []DueRow{}
	for _, p := range r.Plans {
		a, ok := r.Asset(p.AssetID)
		if !ok || a.Retired {
			continue
		}
		rows = append(rows, r.PlanDue(p, asOf))
	}
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if statusRank[a.Status] != statusRank[b.Status] {
			return statusRank[a.Status] < statusRank[b.Status]
		}
		if a.Critical != b.Critical {
			return a.Critical
		}
		if (a.NextOn == "") != (b.NextOn == "") {
			return a.NextOn != ""
		}
		if a.NextOn != b.NextOn {
			return a.NextOn < b.NextOn
		}
		return a.AssetTag < b.AssetTag
	})
	return rows
}

// BoardCounts summarises the board.
type BoardCounts struct {
	Overdue  int `json:"overdue"`
	DueSoon  int `json:"dueSoon"`
	NoMeter  int `json:"noMeter"`
	OK       int `json:"ok"`
	Down     int `json:"down"` // machines with an open breakdown
	Machines int `json:"machines"`
}

// Count summarises board rows and the machines currently down.
func (r *Register) Count(rows []DueRow) BoardCounts {
	var c BoardCounts
	for _, row := range rows {
		switch row.Status {
		case StatusOverdue:
			c.Overdue++
		case StatusDueSoon:
			c.DueSoon++
		case StatusNoMeter:
			c.NoMeter++
		default:
			c.OK++
		}
	}
	for _, a := range r.Assets {
		if a.Retired {
			continue
		}
		c.Machines++
		if r.isDown(a.ID) {
			c.Down++
		}
	}
	return c
}

// Completion is what the person who did a PM reports.
type Completion struct {
	PlanID         string       `json:"planId"`
	DoneOn         string       `json:"doneOn"`
	MeterHours     *float64     `json:"meterHours"`
	DoneBy         string       `json:"doneBy"`
	DurationMin    int          `json:"durationMin"`
	Items          []ItemResult `json:"items"`
	Notes          string       `json:"notes"`
	CertificateRef string       `json:"certificateRef"`
}

// CompletePM records a PM as done. Every checklist line must be answered.
// The due point it was measured against is copied in and the record is
// marked on time or late against it; the next due point then counts from
// this completion. A meter reading given here is also logged as a reading.
func (r *Register) CompletePM(c Completion) (PMRecord, error) {
	p, ok := r.Plan(c.PlanID)
	if !ok {
		return PMRecord{}, errors.New("choose the PM plan that was done")
	}
	if _, err := ParseDate(c.DoneOn); err != nil {
		return PMRecord{}, fmt.Errorf("done on: %w", err)
	}
	if c.DoneBy = strings.TrimSpace(c.DoneBy); c.DoneBy == "" {
		return PMRecord{}, errors.New("record who did the work; an auditor will ask")
	}
	if c.DurationMin < 0 {
		return PMRecord{}, errors.New("time taken cannot be negative")
	}
	if c.MeterHours != nil && *c.MeterHours < 0 {
		return PMRecord{}, errors.New("a meter reading cannot be negative")
	}
	if p.Calibration && strings.TrimSpace(c.CertificateRef) == "" {
		return PMRecord{}, errors.New("a calibration needs the certificate number or where the certificate is kept")
	}

	answered := map[string]ItemResult{}
	for _, it := range c.Items {
		it.Item = strings.TrimSpace(it.Item)
		it.Result = strings.ToLower(strings.TrimSpace(it.Result))
		if it.Result != ResultOK && it.Result != ResultFault && it.Result != ResultNA {
			return PMRecord{}, fmt.Errorf("checklist line %q: answer ok, fault or n/a", it.Item)
		}
		if it.Result == ResultFault && strings.TrimSpace(it.Note) == "" {
			return PMRecord{}, fmt.Errorf("checklist line %q is marked fault: say what was found", it.Item)
		}
		answered[it.Item] = it
	}
	items := []ItemResult{}
	faults := 0
	for _, line := range p.Checklist {
		it, ok := answered[line]
		if !ok {
			return PMRecord{}, fmt.Errorf("checklist line %q has not been answered", line)
		}
		if it.Result == ResultFault {
			faults++
		}
		items = append(items, it)
	}

	meter := c.MeterHours
	if meter == nil {
		if h, _, ok := r.MeterOn(p.AssetID, c.DoneOn); ok {
			meter = ptrF(h)
		} else if p.IntervalHours > 0 {
			return PMRecord{}, errors.New("this plan runs on hours: enter the hour-meter reading at the time of the PM")
		}
	}
	if meter != nil {
		baseOn, baseHours, _ := r.baseline(p)
		if p.IntervalHours > 0 && c.DoneOn >= baseOn && *meter < baseHours {
			return PMRecord{}, fmt.Errorf("the meter cannot read %.1f h: it read %.1f h when this PM was last counted", *meter, baseHours)
		}
	}

	due := r.PlanDue(p, c.DoneOn)
	rec := PMRecord{
		PlanID: p.ID, AssetID: p.AssetID, Title: p.Title, Calibration: p.Calibration,
		DoneOn: c.DoneOn, MeterHours: meter, DoneBy: c.DoneBy, DurationMin: c.DurationMin,
		Items: items, Notes: strings.TrimSpace(c.Notes), CertificateRef: strings.TrimSpace(c.CertificateRef),
		DueOn: due.DueOn, DueHours: due.DueHours, OnTime: true, Faults: faults,
	}
	if rec.DueOn != "" && rec.DoneOn > rec.DueOn {
		rec.OnTime = false
	}
	if rec.DueHours != nil && meter != nil && round1(*meter) > *rec.DueHours {
		rec.OnTime = false
	}

	if c.MeterHours != nil {
		if _, err := r.AddReading(Reading{AssetID: p.AssetID, On: c.DoneOn, Hours: *c.MeterHours}); err != nil {
			return PMRecord{}, err
		}
	}
	rec.ID = r.nextID("M")
	r.Records = append(r.Records, rec)
	return rec, nil
}

// DeleteRecord removes a PM record entered by mistake.
func (r *Register) DeleteRecord(id string) error {
	before := len(r.Records)
	r.Records = filter(r.Records, func(x PMRecord) bool { return x.ID != id })
	if len(r.Records) == before {
		return fmt.Errorf("no PM record with id %s", id)
	}
	return nil
}
