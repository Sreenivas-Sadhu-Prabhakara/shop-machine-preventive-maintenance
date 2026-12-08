package pm

import (
	"bytes"
	"strings"
	"testing"
)

func mustAsset(t *testing.T, r *Register, tag string) Asset {
	t.Helper()
	a, err := r.PutAsset(Asset{Tag: tag, Name: tag + " machine", Kind: "vmc"})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func mustReading(t *testing.T, r *Register, assetID, on string, hours float64) {
	t.Helper()
	if _, err := r.AddReading(Reading{AssetID: assetID, On: on, Hours: hours}); err != nil {
		t.Fatal(err)
	}
}

func allOK(p Plan) []ItemResult {
	out := []ItemResult{}
	for _, item := range p.Checklist {
		out = append(out, ItemResult{Item: item, Result: ResultOK})
	}
	return out
}

// ---------- dates ----------

func TestDateArithmetic(t *testing.T) {
	if got := addDays("2024-02-28", 1); got != "2024-02-29" {
		t.Fatalf("leap day: got %s", got)
	}
	if got := addDays("2025-12-31", 1); got != "2026-01-01" {
		t.Fatalf("year end: got %s", got)
	}
	if got := daysBetween("2026-01-01", "2026-03-01"); got != 59 {
		t.Fatalf("days: got %d", got)
	}
	if got := daysBetween("2026-03-01", "2026-01-01"); got != -59 {
		t.Fatalf("negative days: got %d", got)
	}
	if _, err := ParseDate("01/02/2026"); err == nil {
		t.Fatal("expected a non-ISO date to be refused")
	}
	if ts, err := ParseStamp("2026-05-01T08:30:00"); err != nil || FormatStamp(ts) != "2026-05-01T08:30" {
		t.Fatalf("stamp with seconds: %v %v", ts, err)
	}
}

// ---------- assets ----------

func TestPutAssetValidatesAndRejectsDuplicateTags(t *testing.T) {
	r := New()
	if _, err := r.PutAsset(Asset{Name: "no tag"}); err == nil {
		t.Fatal("expected an asset without a tag to be refused")
	}
	a := mustAsset(t, r, "VMC-01")
	if a.ID == "" || a.Kind != "vmc" {
		t.Fatalf("unexpected asset %+v", a)
	}
	if _, err := r.PutAsset(Asset{Tag: "vmc-01"}); err == nil {
		t.Fatal("expected a duplicate tag (any case) to be refused")
	}
	a.Location = "Bay 2"
	if got, err := r.PutAsset(a); err != nil || got.Location != "Bay 2" || len(r.Assets) != 1 {
		t.Fatalf("update: %+v %v", got, err)
	}
	if _, err := r.PutAsset(Asset{Tag: "X", HoursPerDay: 25}); err == nil {
		t.Fatal("expected 25 hours a day to be refused")
	}
	if _, err := r.PutAsset(Asset{Tag: "X", InstalledOn: "yesterday"}); err == nil {
		t.Fatal("expected a bad install date to be refused")
	}
}

func TestDeleteAssetKeepsHistory(t *testing.T) {
	r := New()
	a := mustAsset(t, r, "LTH-01")
	p, _ := r.PutPlan(Plan{AssetID: a.ID, Title: "Weekly", IntervalDays: 7}, "2026-01-01")
	if _, err := r.CompletePM(Completion{PlanID: p.ID, DoneOn: "2026-01-05", DoneBy: "Ravi"}); err != nil {
		t.Fatal(err)
	}
	if err := r.DeleteAsset(a.ID); err == nil {
		t.Fatal("a machine with records must not be deletable")
	}
	b := mustAsset(t, r, "LTH-02")
	r.PutPlan(Plan{AssetID: b.ID, Title: "Weekly", IntervalDays: 7}, "2026-01-01")
	mustReading(t, r, b.ID, "2026-01-01", 10)
	if err := r.DeleteAsset(b.ID); err != nil {
		t.Fatal(err)
	}
	if len(r.Plans) != 1 || len(r.Readings) != 0 {
		t.Fatalf("plans and readings of the deleted machine should go: %d plans, %d readings", len(r.Plans), len(r.Readings))
	}
}

// ---------- plans ----------

func TestPutPlanValidation(t *testing.T) {
	r := New()
	a := mustAsset(t, r, "VMC-01")
	cases := []Plan{
		{AssetID: "nope", Title: "x", IntervalDays: 7},
		{AssetID: a.ID, Title: "", IntervalDays: 7},
		{AssetID: a.ID, Title: "x"},
		{AssetID: a.ID, Title: "x", IntervalDays: -1},
		{AssetID: a.ID, Title: "x", IntervalDays: 7, StartOn: "soon"},
	}
	for i, c := range cases {
		if _, err := r.PutPlan(c, "2026-01-01"); err == nil {
			t.Errorf("case %d: expected refusal for %+v", i, c)
		}
	}
	mustReading(t, r, a.ID, "2025-12-20", 1200)
	p, err := r.PutPlan(Plan{AssetID: a.ID, Title: "500h", IntervalHours: 500, Checklist: []string{" a ", "", "b"}}, "2026-01-01")
	if err != nil {
		t.Fatal(err)
	}
	if p.StartOn != "2026-01-01" || p.StartHours != 1200 {
		t.Fatalf("start should default to today and the current meter: %+v", p)
	}
	if len(p.Checklist) != 2 || p.Checklist[0] != "a" {
		t.Fatalf("checklist should be trimmed: %q", p.Checklist)
	}
}

// ---------- meter ----------

func TestReadingsMustCountUp(t *testing.T) {
	r := New()
	a := mustAsset(t, r, "CMP-01")
	mustReading(t, r, a.ID, "2026-01-01", 100)
	mustReading(t, r, a.ID, "2026-01-11", 180)
	if _, err := r.AddReading(Reading{AssetID: a.ID, On: "2026-01-20", Hours: 150}); err == nil {
		t.Fatal("a meter going backwards must be refused")
	}
	if _, err := r.AddReading(Reading{AssetID: a.ID, On: "2026-01-05", Hours: 200}); err == nil {
		t.Fatal("a backdated reading above a later one must be refused")
	}
	mustReading(t, r, a.ID, "2026-01-11", 170) // same day replaces
	if len(r.Readings) != 2 {
		t.Fatalf("same-day reading should replace, have %d", len(r.Readings))
	}
	if h, on, ok := r.MeterOn(a.ID, "2026-01-15"); !ok || h != 170 || on != "2026-01-11" {
		t.Fatalf("MeterOn: %v %v %v", h, on, ok)
	}
	if _, _, ok := r.MeterOn(a.ID, "2025-12-31"); ok {
		t.Fatal("no reading before the first")
	}
}

func TestMeterInterpolationAndRunRate(t *testing.T) {
	r := New()
	a := mustAsset(t, r, "VMC-01")
	mustReading(t, r, a.ID, "2026-01-01", 1000)
	mustReading(t, r, a.ID, "2026-01-11", 1100)
	if h, ok := r.MeterAt(a.ID, "2026-01-06"); !ok || h != 1050 {
		t.Fatalf("interpolate: %v %v", h, ok)
	}
	if _, ok := r.MeterAt(a.ID, "2026-01-12"); ok {
		t.Fatal("no extrapolation past the last reading")
	}
	if rate, ok := r.RunRate(a.ID, "2026-02-01"); !ok || rate != 10 {
		t.Fatalf("rate: %v %v", rate, ok)
	}
	// Readings older than the window are ignored once a newer pair exists.
	mustReading(t, r, a.ID, "2026-06-01", 2000)
	mustReading(t, r, a.ID, "2026-06-11", 2200)
	if rate, ok := r.RunRate(a.ID, "2026-06-30"); !ok || rate != 20 {
		t.Fatalf("windowed rate: %v %v", rate, ok)
	}
	b := mustAsset(t, r, "VMC-02")
	mustReading(t, r, b.ID, "2026-01-01", 5)
	if _, ok := r.RunRate(b.ID, "2026-02-01"); ok {
		t.Fatal("one reading gives no rate")
	}
}

// ---------- due ----------

func TestCalendarPlanDue(t *testing.T) {
	r := New()
	a := mustAsset(t, r, "PRS-01")
	p, _ := r.PutPlan(Plan{AssetID: a.ID, Title: "Monthly", IntervalDays: 30}, "2026-01-01")

	cases := []struct {
		asOf   string
		status string
		left   int
	}{
		{"2026-01-10", StatusOK, 21},
		{"2026-01-24", StatusDueSoon, 7}, // default lead 7 days
		{"2026-01-31", StatusDueSoon, 0}, // due today is not yet overdue
		{"2026-02-01", StatusOverdue, -1},
	}
	for _, c := range cases {
		row := r.PlanDue(p, c.asOf)
		if row.Status != c.status || *row.DaysLeft != c.left || row.DueOn != "2026-01-31" {
			t.Errorf("%s: got %s %d due %s, want %s %d", c.asOf, row.Status, *row.DaysLeft, row.DueOn, c.status, c.left)
		}
	}
	// Completing it late moves the next due date from the completion.
	rec, err := r.CompletePM(Completion{PlanID: p.ID, DoneOn: "2026-02-05", DoneBy: "Ana"})
	if err != nil {
		t.Fatal(err)
	}
	if rec.OnTime || rec.DueOn != "2026-01-31" {
		t.Fatalf("late record: %+v", rec)
	}
	row := r.PlanDue(p, "2026-02-06")
	if row.DueOn != "2026-03-07" || row.Status != StatusOK || row.LastDoneOn != "2026-02-05" {
		t.Fatalf("after completion: %+v", row)
	}
}

func TestHoursPlanDueWithEstimateAndProjection(t *testing.T) {
	r := New()
	a := mustAsset(t, r, "VMC-01")
	mustReading(t, r, a.ID, "2026-01-01", 1000)
	p, _ := r.PutPlan(Plan{AssetID: a.ID, Title: "500 h service", IntervalHours: 500}, "2026-01-01")
	if p.StartHours != 1000 {
		t.Fatalf("start hours %v", p.StartHours)
	}
	mustReading(t, r, a.ID, "2026-01-21", 1200) // 10 h a day

	row := r.PlanDue(p, "2026-01-21")
	if row.Status != StatusOK || *row.DueHours != 1500 || *row.HoursLeft != 300 || row.MeterEstimated {
		t.Fatalf("on the reading day: %+v", row)
	}
	if row.ProjectedOn != "2026-02-20" || row.NextOn != "2026-02-20" {
		t.Fatalf("projection: %s", row.ProjectedOn)
	}
	// 26 days later with no new reading: estimated 1460, 40 h left, inside the 50 h lead.
	row = r.PlanDue(p, "2026-02-16")
	if !row.MeterEstimated || *row.MeterHours != 1460 || row.Status != StatusDueSoon {
		t.Fatalf("estimated: %+v", row)
	}
	row = r.PlanDue(p, "2026-02-25")
	if row.Status != StatusOverdue || *row.HoursLeft != -50 {
		t.Fatalf("estimated overdue: %+v", row)
	}
	if !strings.Contains(row.Reason, "estimated") {
		t.Fatalf("reason should admit the estimate: %s", row.Reason)
	}
}

func TestProjectedDateTriggersDueSoon(t *testing.T) {
	r := New()
	r.Settings.LeadHours = 10
	a := mustAsset(t, r, "VMC-01")
	mustReading(t, r, a.ID, "2026-01-01", 0)
	mustReading(t, r, a.ID, "2026-01-11", 200) // 20 h/day
	p, _ := r.PutPlan(Plan{AssetID: a.ID, Title: "250 h", IntervalHours: 250, StartOn: "2026-01-01"}, "2026-01-01")
	row := r.PlanDue(p, "2026-01-11")
	// 50 h left is outside the 10 h lead, but at 20 h/day that is 3 days away.
	if row.Status != StatusDueSoon || row.ProjectedOn != "2026-01-14" {
		t.Fatalf("projection due soon: %+v", row)
	}
}

func TestWhicheverComesFirst(t *testing.T) {
	r := New()
	a := mustAsset(t, r, "CMP-01")
	mustReading(t, r, a.ID, "2026-01-01", 0)
	p, _ := r.PutPlan(Plan{AssetID: a.ID, Title: "Service", IntervalDays: 180, IntervalHours: 100}, "2026-01-01")
	mustReading(t, r, a.ID, "2026-01-20", 120)
	row := r.PlanDue(p, "2026-01-20")
	if row.Basis != "both" || row.Status != StatusOverdue || *row.DaysLeft != 161 {
		t.Fatalf("hours should win: %+v", row)
	}
	// And with no meter reading, an hours+days plan still runs on its days.
	b := mustAsset(t, r, "CMP-02")
	q, _ := r.PutPlan(Plan{AssetID: b.ID, Title: "Service", IntervalDays: 10, IntervalHours: 100}, "2026-01-01")
	row = r.PlanDue(q, "2026-01-12")
	if row.Status != StatusOverdue || !strings.Contains(row.Reason, "no meter reading") {
		t.Fatalf("days fallback: %+v", row)
	}
	c := mustAsset(t, r, "CMP-03")
	h, _ := r.PutPlan(Plan{AssetID: c.ID, Title: "Hours only", IntervalHours: 100}, "2026-01-01")
	if row := r.PlanDue(h, "2026-01-12"); row.Status != StatusNoMeter {
		t.Fatalf("hours-only without a meter: %+v", row)
	}
}

func TestBoardOrderingAndCounts(t *testing.T) {
	r := New()
	a := mustAsset(t, r, "A-1")
	crit, _ := r.PutAsset(Asset{Tag: "C-1", Critical: true})
	retired, _ := r.PutAsset(Asset{Tag: "R-1", Retired: true})
	r.PutPlan(Plan{AssetID: a.ID, Title: "ok", IntervalDays: 100}, "2026-01-01")
	r.PutPlan(Plan{AssetID: a.ID, Title: "overdue", IntervalDays: 5}, "2026-01-01")
	r.PutPlan(Plan{AssetID: crit.ID, Title: "crit overdue", IntervalDays: 9}, "2026-01-01")
	r.PutPlan(Plan{AssetID: retired.ID, Title: "ignored", IntervalDays: 1}, "2026-01-01")
	if _, err := r.PutBreakdown(Breakdown{AssetID: a.ID, FailedAt: "2026-01-11T09:00", Symptom: "Spindle alarm"}); err != nil {
		t.Fatal(err)
	}
	rows := r.Board("2026-01-12")
	if len(rows) != 3 {
		t.Fatalf("retired machines are off the board: %d rows", len(rows))
	}
	if rows[0].Title != "crit overdue" || rows[1].Title != "overdue" || rows[2].Title != "ok" {
		t.Fatalf("order: %s, %s, %s", rows[0].Title, rows[1].Title, rows[2].Title)
	}
	if !rows[1].AssetDown {
		t.Fatal("A-1 is down")
	}
	c := r.Count(rows)
	if c.Overdue != 2 || c.OK != 1 || c.Down != 1 || c.Machines != 2 {
		t.Fatalf("counts: %+v", c)
	}
}

// ---------- completion ----------

func TestCompletePMValidatesChecklistAndCalibration(t *testing.T) {
	r := New()
	a := mustAsset(t, r, "GAU-01")
	p, _ := r.PutPlan(Plan{AssetID: a.ID, Title: "Cal", Calibration: true, IntervalDays: 365, Checklist: []string{"Against standard", "Label applied"}}, "2026-01-01")
	base := Completion{PlanID: p.ID, DoneOn: "2026-06-01", DoneBy: "Lab", CertificateRef: "CAL/2026/114"}

	missing := base
	missing.Items = []ItemResult{{Item: "Against standard", Result: ResultOK}}
	if _, err := r.CompletePM(missing); err == nil || !strings.Contains(err.Error(), "Label applied") {
		t.Fatalf("unanswered line: %v", err)
	}
	fault := base
	fault.Items = []ItemResult{{Item: "Against standard", Result: ResultFault}, {Item: "Label applied", Result: ResultOK}}
	if _, err := r.CompletePM(fault); err == nil {
		t.Fatal("a fault needs a note")
	}
	noCert := base
	noCert.CertificateRef = " "
	noCert.Items = allOK(p)
	if _, err := r.CompletePM(noCert); err == nil {
		t.Fatal("a calibration needs a certificate reference")
	}
	noOne := base
	noOne.DoneBy = ""
	noOne.Items = allOK(p)
	if _, err := r.CompletePM(noOne); err == nil {
		t.Fatal("who did it is required")
	}
	ok := base
	ok.Items = []ItemResult{{Item: "Against standard", Result: ResultFault, Note: "0.02 mm out, adjusted"}, {Item: "Label applied", Result: "OK"}}
	rec, err := r.CompletePM(ok)
	if err != nil {
		t.Fatal(err)
	}
	if !rec.OnTime || rec.Faults != 1 || !rec.Calibration || rec.Items[1].Result != ResultOK {
		t.Fatalf("record: %+v", rec)
	}
}

func TestCompletePMOnHoursLogsReadingAndJudgesLateness(t *testing.T) {
	r := New()
	a := mustAsset(t, r, "VMC-01")
	mustReading(t, r, a.ID, "2026-01-01", 1000)
	p, _ := r.PutPlan(Plan{AssetID: a.ID, Title: "500 h", IntervalHours: 500}, "2026-01-01")
	if _, err := r.CompletePM(Completion{PlanID: p.ID, DoneOn: "2026-03-01", DoneBy: "Ravi"}); err != nil {
		t.Fatal(err) // falls back to the last reading, 1000 h
	}
	if _, err := r.CompletePM(Completion{PlanID: p.ID, DoneOn: "2026-04-01", DoneBy: "Ravi", MeterHours: ptrF(900)}); err == nil {
		t.Fatal("a reading below the last baseline must be refused")
	}
	rec, err := r.CompletePM(Completion{PlanID: p.ID, DoneOn: "2026-04-01", DoneBy: "Ravi", MeterHours: ptrF(1530)})
	if err != nil {
		t.Fatal(err)
	}
	if rec.OnTime || *rec.DueHours != 1500 {
		t.Fatalf("30 h over is late: %+v", rec)
	}
	if h, _, _ := r.MeterOn(a.ID, "2026-04-01"); h != 1530 {
		t.Fatalf("the PM's meter reading should be logged, got %v", h)
	}
	row := r.PlanDue(p, "2026-04-01")
	if *row.DueHours != 2030 || *row.LastDoneHours != 1530 {
		t.Fatalf("next due from the completion: %+v", row)
	}

	b := mustAsset(t, r, "VMC-02")
	q, _ := r.PutPlan(Plan{AssetID: b.ID, Title: "500 h", IntervalHours: 500}, "2026-01-01")
	if _, err := r.CompletePM(Completion{PlanID: q.ID, DoneOn: "2026-03-01", DoneBy: "Ravi"}); err == nil {
		t.Fatal("an hours plan with no meter known needs a reading")
	}
}

// ---------- breakdowns ----------

func TestBreakdownValidation(t *testing.T) {
	r := New()
	a := mustAsset(t, r, "LTH-01")
	bad := []Breakdown{
		{AssetID: "zz", FailedAt: "2026-01-01T08:00", Symptom: "x"},
		{AssetID: a.ID, FailedAt: "today", Symptom: "x"},
		{AssetID: a.ID, FailedAt: "2026-01-01T08:00", Symptom: " "},
		{AssetID: a.ID, FailedAt: "2026-01-01T08:00", RestoredAt: "2026-01-01T07:00", Symptom: "x"},
	}
	for i, b := range bad {
		if _, err := r.PutBreakdown(b); err == nil {
			t.Errorf("case %d should be refused", i)
		}
	}
	open, err := r.PutBreakdown(Breakdown{AssetID: a.ID, FailedAt: "2026-01-01T08:00", Symptom: "Belt snapped"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.PutBreakdown(Breakdown{AssetID: a.ID, FailedAt: "2026-01-02T08:00", Symptom: "Again"}); err == nil {
		t.Fatal("two open breakdowns on one machine must be refused")
	}
	open.RestoredAt = "2026-01-01T11:30"
	open.Action = "Belt replaced"
	if _, err := r.PutBreakdown(open); err != nil {
		t.Fatal(err)
	}
	if r.isDown(a.ID) {
		t.Fatal("restored machine is not down")
	}
}

// ---------- reliability ----------

func TestReliabilityScheduledBasis(t *testing.T) {
	r := New()
	a, _ := r.PutAsset(Asset{Tag: "LTH-01", HoursPerDay: 10})
	add := func(f, rest string) {
		t.Helper()
		if _, err := r.PutBreakdown(Breakdown{AssetID: a.ID, FailedAt: f, RestoredAt: rest, Symptom: "x"}); err != nil {
			t.Fatal(err)
		}
	}
	add("2026-03-05T10:00", "2026-03-05T14:00") // 4 h
	add("2026-03-20T09:00", "2026-03-20T11:00") // 2 h
	add("2026-02-28T20:00", "2026-03-01T02:00") // started before the window: 2 h of downtime inside it, not a failure in it

	rep, err := r.ReliabilityFor("2026-03-01", "2026-03-30", "2026-12-01T00:00")
	if err != nil {
		t.Fatal(err)
	}
	m := rep.Machines[0]
	// 30 days x 10 h = 300 h, less 8 h down = 292 h, over 2 failures.
	if m.Basis != BasisScheduled || m.Failures != 2 || m.Repairs != 2 || m.DowntimeHours != 8 || m.OperatingHours != 292 {
		t.Fatalf("scheduled: %+v", m)
	}
	if *m.MTBFHours != 146 || *m.MTTRHours != 3 {
		t.Fatalf("MTBF %v MTTR %v", *m.MTBFHours, *m.MTTRHours)
	}
	if *m.Availability != 97.99 { // 146 / 149
		t.Fatalf("availability %v", *m.Availability)
	}
	if rep.Period.Days != 30 {
		t.Fatalf("period %+v", rep.Period)
	}
}

func TestReliabilityMeterBasisAndOpenBreakdown(t *testing.T) {
	r := New()
	a := mustAsset(t, r, "VMC-01")
	mustReading(t, r, a.ID, "2026-02-25", 900)
	mustReading(t, r, a.ID, "2026-04-04", 1280) // 10 h a day
	if _, err := r.PutBreakdown(Breakdown{AssetID: a.ID, FailedAt: "2026-03-10T08:00", RestoredAt: "2026-03-10T20:00", Symptom: "ATC jam"}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.PutBreakdown(Breakdown{AssetID: a.ID, FailedAt: "2026-03-31T18:00", Symptom: "Spindle drive fault"}); err != nil {
		t.Fatal(err)
	}
	rep, err := r.ReliabilityFor("2026-03-01", "2026-03-31", "2026-04-02T00:00")
	if err != nil {
		t.Fatal(err)
	}
	m := rep.Machines[0]
	// Meter: 940 on 1 Mar, 1240 on 31 Mar: 300 running hours, 2 failures.
	if m.Basis != BasisMeter || m.OperatingHours != 300 || *m.MTBFHours != 150 {
		t.Fatalf("meter basis: %+v", m)
	}
	// Only the restored breakdown counts toward MTTR; the open one adds 6 h downtime inside March.
	if m.Repairs != 1 || *m.MTTRHours != 12 || !m.StillDown || m.DowntimeHours != 18 {
		t.Fatalf("repairs: %+v", m)
	}
}

func TestReliabilityNoFailuresAndCompliance(t *testing.T) {
	r := New()
	a := mustAsset(t, r, "PRS-01")
	p, _ := r.PutPlan(Plan{AssetID: a.ID, Title: "Weekly", IntervalDays: 7}, "2026-01-01")
	r.CompletePM(Completion{PlanID: p.ID, DoneOn: "2026-01-08", DoneBy: "x"}) // on time
	r.CompletePM(Completion{PlanID: p.ID, DoneOn: "2026-01-20", DoneBy: "x"}) // due 15th: late
	r.CompletePM(Completion{PlanID: p.ID, DoneOn: "2026-01-27", DoneBy: "x"}) // on time
	r.CompletePM(Completion{PlanID: p.ID, DoneOn: "2026-02-03", DoneBy: "x"}) // on time
	rep, err := r.ReliabilityFor("2026-01-01", "2026-01-31", "2026-06-01T00:00")
	if err != nil {
		t.Fatal(err)
	}
	m := rep.Machines[0]
	if m.MTBFHours != nil || m.MTTRHours != nil || m.Availability != nil {
		t.Fatalf("no failures means no MTBF figure: %+v", m)
	}
	if m.PMDone != 3 || m.PMOnTime != 2 || *m.PMCompliance != 66.67 {
		t.Fatalf("compliance: %+v", m)
	}
	if rep.Shop.PMDone != 3 {
		t.Fatalf("shop roll-up: %+v", rep.Shop)
	}
}

func TestReliabilityPeriodErrorsAndCap(t *testing.T) {
	r := New()
	mustAsset(t, r, "X-1")
	if _, err := r.ReliabilityFor("2026-02-01", "2026-01-01", "2026-06-01T00:00"); err == nil {
		t.Fatal("reversed period")
	}
	if _, err := r.ReliabilityFor("2026-07-01", "2026-07-31", "2026-06-01T00:00"); err == nil {
		t.Fatal("future period")
	}
	rep, err := r.ReliabilityFor("2026-06-01", "2026-06-30", "2026-06-11T00:00")
	if err != nil {
		t.Fatal(err)
	}
	if rep.Period.To != "2026-06-10" || rep.Period.Days != 10 || rep.Machines[0].OperatingHours != 80 {
		t.Fatalf("period capped at now: %+v %+v", rep.Period, rep.Machines[0])
	}
}

func TestShopRollUpAndOrdering(t *testing.T) {
	r := New()
	a := mustAsset(t, r, "A")
	b := mustAsset(t, r, "B")
	for _, f := range []string{"2026-01-02T08:00", "2026-01-03T08:00"} {
		r.PutBreakdown(Breakdown{AssetID: b.ID, FailedAt: f, RestoredAt: f[:11] + "09:00", Symptom: "x"})
	}
	r.PutBreakdown(Breakdown{AssetID: a.ID, FailedAt: "2026-01-04T08:00", RestoredAt: "2026-01-04T11:00", Symptom: "x"})
	rep, _ := r.ReliabilityFor("2026-01-01", "2026-01-10", "2026-02-01T00:00")
	if rep.Machines[0].AssetTag != "B" {
		t.Fatal("most failures first")
	}
	s := rep.Shop
	// 2 machines x 10 days x 8 h = 160 h less 5 h down = 155 h; 3 failures; 5 h repair over 3.
	if s.Failures != 3 || s.OperatingHours != 155 || *s.MTBFHours != 51.7 || *s.MTTRHours != 1.67 || s.Basis != BasisScheduled {
		t.Fatalf("shop: %+v", s)
	}
}

// ---------- history ----------

func TestHistoryAndCSV(t *testing.T) {
	r := New()
	a := mustAsset(t, r, "LTH-01")
	p, _ := r.PutPlan(Plan{AssetID: a.ID, Title: "Weekly", IntervalDays: 7, Checklist: []string{"Oil", "Guards"}}, "2026-01-01")
	r.CompletePM(Completion{PlanID: p.ID, DoneOn: "2026-01-07", DoneBy: "Ravi", DurationMin: 45,
		Items: []ItemResult{{Item: "Oil", Result: ResultFault, Note: "=leak at pump"}, {Item: "Guards", Result: ResultNA}}})
	r.PutBreakdown(Breakdown{AssetID: a.ID, FailedAt: "2026-01-05T10:00", RestoredAt: "2026-01-05T13:30", Symptom: "Chuck won't clamp", Cause: "Hydraulic seal", By: "Ravi"})
	h := r.History(a.ID)
	if len(h) != 2 || h[0].Kind != EntryPM || h[1].Kind != EntryBreakdown {
		t.Fatalf("history newest first: %+v", h)
	}
	if h[0].Hours != 0.75 || !strings.Contains(h[0].Outcome, "1 of 2 checks done, 1 fault") || !strings.Contains(h[0].Detail, "FAULT Oil") {
		t.Fatalf("pm entry: %+v", h[0])
	}
	if h[1].Hours != 3.5 || h[1].Outcome != "restored 2026-01-05T13:30" {
		t.Fatalf("breakdown entry: %+v", h[1])
	}
	if len(r.History("other")) != 0 {
		t.Fatal("filter by asset")
	}
	var buf bytes.Buffer
	if err := WriteHistoryCSV(&buf, h); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if !strings.HasPrefix(out, "date,type,asset_tag") || !strings.Contains(out, "2026-01-07,PM,LTH-01") {
		t.Fatalf("csv: %s", out)
	}
	if strings.Contains(out, "\n=") || strings.Contains(out, ",=") {
		t.Fatalf("formula cells must be neutralised: %s", out)
	}
	buf.Reset()
	mustReading(t, r, a.ID, "2026-01-07", 321.5)
	if err := WriteAssetsCSV(&buf, r); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "Weekly (every 7 days)") || !strings.Contains(buf.String(), "321.5,2026-01-07") {
		t.Fatalf("assets csv: %s", buf.String())
	}
}

func TestCSVSafeKeepsNegativeNumbers(t *testing.T) {
	got := csvSafe("-5", "-x", "+1", "@a", "ok")
	want := []string{"-5", "'-x", "+1", "'@a", "ok"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("csvSafe[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestTemplatesAreUsablePlans(t *testing.T) {
	r := New()
	for _, tpl := range Templates() {
		a, err := r.PutAsset(Asset{Tag: tpl.Kind + "-" + tpl.Title, Kind: tpl.Kind})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := r.PutPlan(Plan{AssetID: a.ID, Title: tpl.Title, Calibration: tpl.Calibration,
			IntervalDays: tpl.IntervalDays, IntervalHours: tpl.IntervalHours, Checklist: tpl.Checklist}, "2026-01-01"); err != nil {
			t.Fatalf("template %s: %v", tpl.Title, err)
		}
	}
}

func TestNormaliseAndSettings(t *testing.T) {
	r := &Register{}
	r.Normalise()
	if r.Settings.LeadDays != DefaultLeadDays || r.Assets == nil || r.Breakdowns == nil {
		t.Fatalf("normalise: %+v", r)
	}
	if ValidateSettings(Settings{HoursPerDay: 30}) == nil || ValidateSettings(Settings{LeadDays: -1}) == nil {
		t.Fatal("bad settings accepted")
	}
	if ValidateSettings(Settings{LeadDays: 14, LeadHours: 25, HoursPerDay: 16}) != nil {
		t.Fatal("good settings refused")
	}
}
