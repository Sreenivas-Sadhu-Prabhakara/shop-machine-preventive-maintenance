// Package pm is the pure logic of the preventive-maintenance scheduler: the
// asset register, PM plans by calendar days or running hours, hour-meter
// readings, PM completion records with checklists, breakdown logging, the due
// board and per-machine MTBF and MTTR. It does no I/O.
package pm

import (
	"errors"
	"fmt"
	"sort"
	"strings"
)

// Default settings. These are this tool's own conventions, not a rule from
// any standard, and every one is editable in Settings.
const (
	DefaultLeadDays    = 7    // a calendar PM shows "due soon" this many days ahead
	DefaultLeadHours   = 50.0 // an hours PM shows "due soon" this many running hours ahead
	DefaultHoursPerDay = 8.0  // planned running hours a day, for MTBF when no meter covers the period
	RunRateWindowDays  = 90   // meter readings from this many days back set the hours-a-day run rate
)

// Settings are the shop-wide defaults.
type Settings struct {
	Shop        string  `json:"shop"`
	LeadDays    int     `json:"leadDays"`
	LeadHours   float64 `json:"leadHours"`
	HoursPerDay float64 `json:"hoursPerDay"`
}

// Asset is one machine, or one measuring instrument, on the register.
type Asset struct {
	ID          string  `json:"id"`
	Tag         string  `json:"tag"`  // the shop's own asset number, e.g. VMC-02
	Name        string  `json:"name"` // e.g. "Haas VF-2 vertical machining centre"
	Kind        string  `json:"kind"` // lathe, vmc, compressor, press, gauge, other
	Make        string  `json:"make"`
	Model       string  `json:"model"`
	Serial      string  `json:"serial"`
	Location    string  `json:"location"`
	InstalledOn string  `json:"installedOn"`
	Critical    bool    `json:"critical"`    // a breakdown stops the shop or a key customer's job
	HoursPerDay float64 `json:"hoursPerDay"` // 0 means use the shop default
	Retired     bool    `json:"retired"`
	Notes       string  `json:"notes"`
}

// Plan is one recurring PM task for one asset. It falls due after
// IntervalDays calendar days, after IntervalHours running hours on the meter,
// or whichever comes first when both are set. The next due point is counted
// from when it was last actually done (a floating schedule).
type Plan struct {
	ID            string   `json:"id"`
	AssetID       string   `json:"assetId"`
	Title         string   `json:"title"`
	Calibration   bool     `json:"calibration"` // a calibration or verification of a measuring instrument
	IntervalDays  int      `json:"intervalDays"`
	IntervalHours float64  `json:"intervalHours"`
	LeadDays      int      `json:"leadDays"`  // 0 means the shop default
	LeadHours     float64  `json:"leadHours"` // 0 means the shop default
	StartOn       string   `json:"startOn"`   // the baseline until it is first done
	StartHours    float64  `json:"startHours"`
	Checklist     []string `json:"checklist"`
}

// Reading is one hour-meter (spindle-hours, running-hours) reading.
type Reading struct {
	ID      string  `json:"id"`
	AssetID string  `json:"assetId"`
	On      string  `json:"on"`
	Hours   float64 `json:"hours"`
}

// Item results.
const (
	ResultOK    = "ok"
	ResultFault = "fault"
	ResultNA    = "na"
)

// ItemResult is one ticked checklist line on a completed PM.
type ItemResult struct {
	Item   string `json:"item"`
	Result string `json:"result"` // ok, fault, na
	Note   string `json:"note"`
}

// PMRecord is the evidence that a PM was done: when, at what meter reading,
// by whom, what was checked and what was found. The plan's title and due
// point are copied in, so the record still reads correctly if the plan is
// later changed or deleted.
type PMRecord struct {
	ID             string       `json:"id"`
	PlanID         string       `json:"planId"`
	AssetID        string       `json:"assetId"`
	Title          string       `json:"title"`
	Calibration    bool         `json:"calibration"`
	DoneOn         string       `json:"doneOn"`
	MeterHours     *float64     `json:"meterHours,omitempty"`
	DoneBy         string       `json:"doneBy"`
	DurationMin    int          `json:"durationMin"`
	Items          []ItemResult `json:"items"`
	Notes          string       `json:"notes"`
	CertificateRef string       `json:"certificateRef"` // where the calibration certificate is kept
	DueOn          string       `json:"dueOn,omitempty"`
	DueHours       *float64     `json:"dueHours,omitempty"`
	OnTime         bool         `json:"onTime"`
	Faults         int          `json:"faults"`
}

// Breakdown is one unplanned failure. RestoredAt is empty while the machine
// is still down.
type Breakdown struct {
	ID         string   `json:"id"`
	AssetID    string   `json:"assetId"`
	FailedAt   string   `json:"failedAt"`
	RestoredAt string   `json:"restoredAt"`
	MeterHours *float64 `json:"meterHours,omitempty"`
	Symptom    string   `json:"symptom"`
	Cause      string   `json:"cause"`
	Action     string   `json:"action"`
	By         string   `json:"by"`
}

// Register is everything the tool stores.
type Register struct {
	Settings   Settings    `json:"settings"`
	Assets     []Asset     `json:"assets"`
	Plans      []Plan      `json:"plans"`
	Readings   []Reading   `json:"readings"`
	Records    []PMRecord  `json:"records"`
	Breakdowns []Breakdown `json:"breakdowns"`
	Seq        int         `json:"seq"`
}

// New is an empty register with the default settings.
func New() *Register {
	r := &Register{}
	r.Normalise()
	return r
}

// Normalise fills defaults and replaces nil slices, so a hand-edited or
// older data file loads cleanly and the API never returns null for a list.
func (r *Register) Normalise() {
	if r.Settings.LeadDays <= 0 {
		r.Settings.LeadDays = DefaultLeadDays
	}
	if r.Settings.LeadHours <= 0 {
		r.Settings.LeadHours = DefaultLeadHours
	}
	if r.Settings.HoursPerDay <= 0 || r.Settings.HoursPerDay > 24 {
		r.Settings.HoursPerDay = DefaultHoursPerDay
	}
	if r.Assets == nil {
		r.Assets = []Asset{}
	}
	if r.Plans == nil {
		r.Plans = []Plan{}
	}
	for i := range r.Plans {
		if r.Plans[i].Checklist == nil {
			r.Plans[i].Checklist = []string{}
		}
	}
	if r.Readings == nil {
		r.Readings = []Reading{}
	}
	if r.Records == nil {
		r.Records = []PMRecord{}
	}
	for i := range r.Records {
		if r.Records[i].Items == nil {
			r.Records[i].Items = []ItemResult{}
		}
	}
	if r.Breakdowns == nil {
		r.Breakdowns = []Breakdown{}
	}
}

// ValidateSettings refuses settings that would make the board meaningless.
func ValidateSettings(s Settings) error {
	if s.LeadDays < 0 || s.LeadDays > 365 {
		return errors.New("the due-soon window must be between 0 and 365 days")
	}
	if s.LeadHours < 0 || s.LeadHours > 10000 {
		return errors.New("the due-soon window must be between 0 and 10000 running hours")
	}
	if s.HoursPerDay < 0 || s.HoursPerDay > 24 {
		return errors.New("planned running hours must be between 0 and 24 a day")
	}
	return nil
}

func (r *Register) nextID(prefix string) string {
	r.Seq++
	return fmt.Sprintf("%s%d", prefix, r.Seq)
}

// Asset finds an asset by id.
func (r *Register) Asset(id string) (Asset, bool) {
	for _, a := range r.Assets {
		if a.ID == id {
			return a, true
		}
	}
	return Asset{}, false
}

// Plan finds a plan by id.
func (r *Register) Plan(id string) (Plan, bool) {
	for _, p := range r.Plans {
		if p.ID == id {
			return p, true
		}
	}
	return Plan{}, false
}

func (r *Register) hoursPerDay(a Asset) float64 {
	if a.HoursPerDay > 0 {
		return a.HoursPerDay
	}
	return r.Settings.HoursPerDay
}

// PutAsset adds an asset (empty ID) or replaces one.
func (r *Register) PutAsset(a Asset) (Asset, error) {
	a.Tag = strings.TrimSpace(a.Tag)
	a.Name = strings.TrimSpace(a.Name)
	a.Kind = strings.ToLower(strings.TrimSpace(a.Kind))
	if a.Tag == "" {
		return Asset{}, errors.New("every machine needs an asset number (its tag), e.g. LTH-01")
	}
	if a.Name == "" {
		a.Name = a.Tag
	}
	if a.Kind == "" {
		a.Kind = "other"
	}
	if a.InstalledOn != "" {
		if _, err := ParseDate(a.InstalledOn); err != nil {
			return Asset{}, fmt.Errorf("installed on: %w", err)
		}
	}
	if a.HoursPerDay < 0 || a.HoursPerDay > 24 {
		return Asset{}, errors.New("planned running hours must be between 0 and 24 a day")
	}
	for _, other := range r.Assets {
		if other.ID != a.ID && strings.EqualFold(other.Tag, a.Tag) {
			return Asset{}, fmt.Errorf("asset number %s is already used by %s", a.Tag, other.Name)
		}
	}
	if a.ID == "" {
		a.ID = r.nextID("A")
		r.Assets = append(r.Assets, a)
		return a, nil
	}
	for i := range r.Assets {
		if r.Assets[i].ID == a.ID {
			r.Assets[i] = a
			return a, nil
		}
	}
	return Asset{}, fmt.Errorf("no machine with id %s", a.ID)
}

// DeleteAsset removes an asset that has no history. A machine with PM
// records or breakdowns is evidence for an audit: retire it instead.
func (r *Register) DeleteAsset(id string) error {
	if _, ok := r.Asset(id); !ok {
		return fmt.Errorf("no machine with id %s", id)
	}
	for _, rec := range r.Records {
		if rec.AssetID == id {
			return errors.New("this machine has maintenance records; mark it retired instead so its history is kept")
		}
	}
	for _, b := range r.Breakdowns {
		if b.AssetID == id {
			return errors.New("this machine has breakdowns on record; mark it retired instead so its history is kept")
		}
	}
	r.Assets = filter(r.Assets, func(a Asset) bool { return a.ID != id })
	r.Plans = filter(r.Plans, func(p Plan) bool { return p.AssetID != id })
	r.Readings = filter(r.Readings, func(x Reading) bool { return x.AssetID != id })
	return nil
}

// PutPlan adds a plan (empty ID) or replaces one. today is the default start.
func (r *Register) PutPlan(p Plan, today string) (Plan, error) {
	p.Title = strings.TrimSpace(p.Title)
	if _, ok := r.Asset(p.AssetID); !ok {
		return Plan{}, errors.New("choose the machine this plan is for")
	}
	if p.Title == "" {
		return Plan{}, errors.New("give the plan a title, e.g. \"Monthly lubrication\"")
	}
	if p.IntervalDays < 0 || p.IntervalHours < 0 || p.LeadDays < 0 || p.LeadHours < 0 {
		return Plan{}, errors.New("intervals and lead times cannot be negative")
	}
	if p.IntervalDays == 0 && p.IntervalHours == 0 {
		return Plan{}, errors.New("set an interval in days, in running hours, or both (whichever comes first)")
	}
	if p.IntervalDays > 3660 {
		return Plan{}, errors.New("an interval of more than ten years is not a maintenance plan")
	}
	if p.StartOn == "" {
		p.StartOn = today
	}
	if _, err := ParseDate(p.StartOn); err != nil {
		return Plan{}, fmt.Errorf("start date: %w", err)
	}
	if p.IntervalHours > 0 && p.StartHours == 0 {
		if h, _, ok := r.MeterOn(p.AssetID, p.StartOn); ok {
			p.StartHours = h
		}
	}
	if p.StartHours < 0 {
		return Plan{}, errors.New("the starting meter reading cannot be negative")
	}
	items := []string{}
	for _, item := range p.Checklist {
		if item = strings.TrimSpace(item); item != "" {
			items = append(items, item)
		}
	}
	p.Checklist = items
	if p.ID == "" {
		p.ID = r.nextID("P")
		r.Plans = append(r.Plans, p)
		return p, nil
	}
	for i := range r.Plans {
		if r.Plans[i].ID == p.ID {
			r.Plans[i] = p
			return p, nil
		}
	}
	return Plan{}, fmt.Errorf("no plan with id %s", p.ID)
}

// DeletePlan removes a plan. Its completed records stay: they carry their
// own copy of the title.
func (r *Register) DeletePlan(id string) error {
	if _, ok := r.Plan(id); !ok {
		return fmt.Errorf("no plan with id %s", id)
	}
	r.Plans = filter(r.Plans, func(p Plan) bool { return p.ID != id })
	return nil
}

// AddReading logs an hour-meter reading. A reading on a day that already
// has one replaces it. A meter only counts up, so a reading lower than an
// earlier one, or higher than a later one, is refused as a typing mistake.
func (r *Register) AddReading(in Reading) (Reading, error) {
	if _, ok := r.Asset(in.AssetID); !ok {
		return Reading{}, errors.New("choose the machine the reading is from")
	}
	if _, err := ParseDate(in.On); err != nil {
		return Reading{}, err
	}
	if in.Hours < 0 {
		return Reading{}, errors.New("a meter reading cannot be negative")
	}
	in.Hours = round1(in.Hours)
	for _, x := range r.Readings {
		if x.AssetID != in.AssetID || x.On == in.On {
			continue
		}
		if x.On < in.On && x.Hours > in.Hours {
			return Reading{}, fmt.Errorf("the meter read %.1f h on %s, so it cannot read %.1f h on %s; if the meter was replaced, retire this asset and add the machine again", x.Hours, x.On, in.Hours, in.On)
		}
		if x.On > in.On && x.Hours < in.Hours {
			return Reading{}, fmt.Errorf("the meter read %.1f h later, on %s, so it cannot read %.1f h on %s", x.Hours, x.On, in.Hours, in.On)
		}
	}
	for i := range r.Readings {
		if r.Readings[i].AssetID == in.AssetID && r.Readings[i].On == in.On {
			in.ID = r.Readings[i].ID
			r.Readings[i] = in
			return in, nil
		}
	}
	in.ID = r.nextID("R")
	r.Readings = append(r.Readings, in)
	return in, nil
}

// DeleteReading removes a reading.
func (r *Register) DeleteReading(id string) error {
	before := len(r.Readings)
	r.Readings = filter(r.Readings, func(x Reading) bool { return x.ID != id })
	if len(r.Readings) == before {
		return fmt.Errorf("no reading with id %s", id)
	}
	return nil
}

// readings returns an asset's readings sorted by date.
func (r *Register) readings(assetID string) []Reading {
	out := []Reading{}
	for _, x := range r.Readings {
		if x.AssetID == assetID {
			out = append(out, x)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].On < out[j].On })
	return out
}

// MeterOn is the latest meter reading on or before date.
func (r *Register) MeterOn(assetID, date string) (hours float64, on string, ok bool) {
	for _, x := range r.readings(assetID) {
		if x.On > date {
			break
		}
		hours, on, ok = x.Hours, x.On, true
	}
	return hours, on, ok
}

// RunRate is the average running hours a day over the RunRateWindowDays
// before the latest reading on or before date. It needs two readings on
// different days and a meter that moved.
func (r *Register) RunRate(assetID, date string) (float64, bool) {
	var upto []Reading
	for _, x := range r.readings(assetID) {
		if x.On <= date {
			upto = append(upto, x)
		}
	}
	if len(upto) < 2 {
		return 0, false
	}
	last := upto[len(upto)-1]
	cutoff := addDays(last.On, -RunRateWindowDays)
	first := upto[len(upto)-2] // at least the previous reading, even if older than the window
	for _, x := range upto[:len(upto)-1] {
		if x.On >= cutoff {
			first = x
			break
		}
	}
	days := daysBetween(first.On, last.On)
	if days <= 0 || last.Hours <= first.Hours {
		return 0, false
	}
	return (last.Hours - first.Hours) / float64(days), true
}

// MeterAt interpolates the meter on a date that lies between two readings
// (inclusive). Outside the readings it is unknown.
func (r *Register) MeterAt(assetID, date string) (float64, bool) {
	rs := r.readings(assetID)
	for i, x := range rs {
		if x.On == date {
			return x.Hours, true
		}
		if x.On > date {
			if i == 0 {
				return 0, false
			}
			prev := rs[i-1]
			span := daysBetween(prev.On, x.On)
			frac := float64(daysBetween(prev.On, date)) / float64(span)
			return prev.Hours + frac*(x.Hours-prev.Hours), true
		}
	}
	return 0, false
}

func filter[T any](in []T, keep func(T) bool) []T {
	out := in[:0]
	for _, x := range in {
		if keep(x) {
			out = append(out, x)
		}
	}
	return out
}
