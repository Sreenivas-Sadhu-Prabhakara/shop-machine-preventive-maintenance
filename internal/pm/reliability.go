package pm

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

// PutBreakdown logs a failure (empty ID) or updates one, typically to fill
// in when the machine was restored and what was done.
func (r *Register) PutBreakdown(b Breakdown) (Breakdown, error) {
	if _, ok := r.Asset(b.AssetID); !ok {
		return Breakdown{}, errors.New("choose the machine that broke down")
	}
	failed, err := ParseStamp(b.FailedAt)
	if err != nil {
		return Breakdown{}, fmt.Errorf("failed at: %w", err)
	}
	b.FailedAt = FormatStamp(failed)
	if strings.TrimSpace(b.RestoredAt) != "" {
		restored, err := ParseStamp(b.RestoredAt)
		if err != nil {
			return Breakdown{}, fmt.Errorf("restored at: %w", err)
		}
		if restored.Before(failed) {
			return Breakdown{}, errors.New("the machine cannot be restored before it failed")
		}
		b.RestoredAt = FormatStamp(restored)
	} else {
		b.RestoredAt = ""
	}
	if b.MeterHours != nil && *b.MeterHours < 0 {
		return Breakdown{}, errors.New("a meter reading cannot be negative")
	}
	if b.Symptom = strings.TrimSpace(b.Symptom); b.Symptom == "" {
		return Breakdown{}, errors.New("describe the failure, e.g. \"spindle stalls under load\"")
	}
	b.Cause, b.Action, b.By = strings.TrimSpace(b.Cause), strings.TrimSpace(b.Action), strings.TrimSpace(b.By)
	for _, other := range r.Breakdowns {
		if other.ID != b.ID && other.AssetID == b.AssetID && other.RestoredAt == "" && b.RestoredAt == "" {
			return Breakdown{}, fmt.Errorf("this machine is already logged as down since %s; close that breakdown first", other.FailedAt)
		}
	}
	if b.ID == "" {
		b.ID = r.nextID("B")
		r.Breakdowns = append(r.Breakdowns, b)
		return b, nil
	}
	for i := range r.Breakdowns {
		if r.Breakdowns[i].ID == b.ID {
			r.Breakdowns[i] = b
			return b, nil
		}
	}
	return Breakdown{}, fmt.Errorf("no breakdown with id %s", b.ID)
}

// DeleteBreakdown removes a breakdown entered by mistake.
func (r *Register) DeleteBreakdown(id string) error {
	before := len(r.Breakdowns)
	r.Breakdowns = filter(r.Breakdowns, func(x Breakdown) bool { return x.ID != id })
	if len(r.Breakdowns) == before {
		return fmt.Errorf("no breakdown with id %s", id)
	}
	return nil
}

func (r *Register) isDown(assetID string) bool {
	for _, b := range r.Breakdowns {
		if b.AssetID == assetID && b.RestoredAt == "" {
			return true
		}
	}
	return false
}

// Operating-time bases for MTBF.
const (
	BasisMeter     = "meter"     // running hours from hour-meter readings either side of the period
	BasisScheduled = "scheduled" // planned hours a day times days, less downtime
)

// Reliability is one machine's (or the whole shop's) figures for a period.
type Reliability struct {
	AssetID        string   `json:"assetId"`
	AssetTag       string   `json:"assetTag"`
	AssetName      string   `json:"assetName"`
	Failures       int      `json:"failures"` // breakdowns that started in the period
	Repairs        int      `json:"repairs"`  // of those, the ones restored
	StillDown      bool     `json:"stillDown"`
	DowntimeHours  float64  `json:"downtimeHours"`  // down time falling inside the period
	RepairHours    float64  `json:"repairHours"`    // full duration of the restored ones
	OperatingHours float64  `json:"operatingHours"` // the uptime MTBF divides
	Basis          string   `json:"basis"`
	MTBFHours      *float64 `json:"mtbfHours,omitempty"` // absent with no failures: nothing to divide by
	MTTRHours      *float64 `json:"mttrHours,omitempty"` // absent with no completed repair
	Availability   *float64 `json:"availabilityPct,omitempty"`
	PMDone         int      `json:"pmDone"`
	PMOnTime       int      `json:"pmOnTime"`
	PMCompliance   *float64 `json:"pmCompliancePct,omitempty"`
}

// Period is the window figures were computed over.
type Period struct {
	From string `json:"from"`
	To   string `json:"to"` // capped at now when the period runs into the future
	Days int    `json:"days"`
}

// ReliabilityReport is the per-machine table and the shop total.
type ReliabilityReport struct {
	Period   Period        `json:"period"`
	Machines []Reliability `json:"machines"`
	Shop     Reliability   `json:"shop"`
}

// ReliabilityFor computes MTBF, MTTR, availability and PM compliance per
// machine over the dates from..to inclusive, as seen at now ("YYYY-MM-DDTHH:MM").
//
//	MTBF = operating hours / failures
//	MTTR = hours from failure to restoration, summed / repairs completed
//	availability = MTBF / (MTBF + MTTR)
//
// Operating hours come from the hour meter when readings sit on or before the
// first day and on or after the last, which is the true running time;
// otherwise from the machine's planned hours a day, less the downtime, which
// is an approximation and is labelled as such.
func (r *Register) ReliabilityFor(from, to, now string) (ReliabilityReport, error) {
	fromT, err := ParseDate(from)
	if err != nil {
		return ReliabilityReport{}, fmt.Errorf("from: %w", err)
	}
	toT, err := ParseDate(to)
	if err != nil {
		return ReliabilityReport{}, fmt.Errorf("to: %w", err)
	}
	nowT, err := ParseStamp(now)
	if err != nil {
		return ReliabilityReport{}, err
	}
	if toT.Before(fromT) {
		return ReliabilityReport{}, errors.New("the period ends before it starts")
	}
	start := fromT
	end := toT.AddDate(0, 0, 1)
	if nowT.Before(end) {
		end = nowT
	}
	if !end.After(start) {
		return ReliabilityReport{}, errors.New("the period has not started yet")
	}
	toEff := FormatDate(end.Add(-time.Minute))
	report := ReliabilityReport{
		Period:   Period{From: from, To: toEff, Days: daysBetween(from, toEff) + 1},
		Machines: []Reliability{},
	}
	shop := Reliability{AssetTag: "ALL", AssetName: "Whole shop", Basis: "mixed"}
	bases := map[string]bool{}

	for _, a := range r.Assets {
		m := Reliability{AssetID: a.ID, AssetTag: a.Tag, AssetName: a.Name}
		for _, b := range r.Breakdowns {
			if b.AssetID != a.ID {
				continue
			}
			failed, err := ParseStamp(b.FailedAt)
			if err != nil {
				continue
			}
			restored := nowT
			if b.RestoredAt != "" {
				if t, err := ParseStamp(b.RestoredAt); err == nil {
					restored = t
				}
			}
			// Downtime is the overlap with the period, whenever it started.
			lo, hi := maxTime(failed, start), minTime(restored, end)
			if hi.After(lo) {
				m.DowntimeHours += hi.Sub(lo).Hours()
			}
			if failed.Before(start) || !failed.Before(end) {
				continue
			}
			m.Failures++
			if b.RestoredAt == "" {
				m.StillDown = true
				continue
			}
			m.Repairs++
			m.RepairHours += restored.Sub(failed).Hours()
		}

		startH, okStart := r.MeterAt(a.ID, from)
		endH, okEnd := r.MeterAt(a.ID, toEff)
		if okStart && okEnd {
			m.Basis = BasisMeter
			m.OperatingHours = endH - startH
		} else {
			m.Basis = BasisScheduled
			scheduled := r.hoursPerDay(a) * end.Sub(start).Hours() / 24
			// shortcut: all downtime is subtracted, including any outside
			// shift hours; log meter readings for the true running time.
			m.OperatingHours = max(scheduled-m.DowntimeHours, 0)
		}
		bases[m.Basis] = true

		for _, rec := range r.Records {
			if rec.AssetID == a.ID && rec.DoneOn >= from && rec.DoneOn <= toEff {
				m.PMDone++
				if rec.OnTime {
					m.PMOnTime++
				}
			}
		}
		finish(&m)
		if a.Retired && m.Failures == 0 && m.PMDone == 0 && m.DowntimeHours == 0 {
			continue
		}
		report.Machines = append(report.Machines, m)

		shop.Failures += m.Failures
		shop.Repairs += m.Repairs
		shop.DowntimeHours += m.DowntimeHours
		shop.RepairHours += m.RepairHours
		shop.OperatingHours += m.OperatingHours
		shop.PMDone += m.PMDone
		shop.PMOnTime += m.PMOnTime
		shop.StillDown = shop.StillDown || m.StillDown
	}
	if len(bases) == 1 {
		for b := range bases {
			shop.Basis = b
		}
	}
	finish(&shop)
	report.Shop = shop

	// Worst actors first: most failures, then most downtime.
	sort.SliceStable(report.Machines, func(i, j int) bool {
		a, b := report.Machines[i], report.Machines[j]
		if a.Failures != b.Failures {
			return a.Failures > b.Failures
		}
		if a.DowntimeHours != b.DowntimeHours {
			return a.DowntimeHours > b.DowntimeHours
		}
		return a.AssetTag < b.AssetTag
	})
	return report, nil
}

func finish(m *Reliability) {
	m.DowntimeHours = round1(m.DowntimeHours)
	m.RepairHours = round1(m.RepairHours)
	m.OperatingHours = round1(m.OperatingHours)
	if m.Failures > 0 {
		m.MTBFHours = ptrF(round1(m.OperatingHours / float64(m.Failures)))
	}
	if m.Repairs > 0 {
		m.MTTRHours = ptrF(round2(m.RepairHours / float64(m.Repairs)))
	}
	if m.MTBFHours != nil && m.MTTRHours != nil && *m.MTBFHours+*m.MTTRHours > 0 {
		m.Availability = ptrF(round2(*m.MTBFHours / (*m.MTBFHours + *m.MTTRHours) * 100))
	}
	if m.PMDone > 0 {
		m.PMCompliance = ptrF(round2(float64(m.PMOnTime) / float64(m.PMDone) * 100))
	}
}

func maxTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}
