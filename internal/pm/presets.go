package pm

// Template is a starting PM plan for a kind of machine. The checklists are
// common shop-floor practice; the intervals are placeholders only. The
// right interval is the one in the machine maker's manual, adjusted for how
// hard the machine works, and the interface says so wherever a template is
// offered.
type Template struct {
	Kind          string   `json:"kind"`
	Title         string   `json:"title"`
	Calibration   bool     `json:"calibration"`
	IntervalDays  int      `json:"intervalDays"`
	IntervalHours float64  `json:"intervalHours"`
	Checklist     []string `json:"checklist"`
}

// Kinds are the machine kinds the register offers.
var Kinds = []string{"lathe", "vmc", "compressor", "press", "gauge", "other"}

// Templates returns the starting plans.
func Templates() []Template {
	return []Template{
		{Kind: "lathe", Title: "Weekly lathe check", IntervalDays: 7, Checklist: []string{
			"Way-lube and headstock oil at level",
			"Coolant level and condition; tramp oil skimmed",
			"Chips cleared from ways, chuck and tailstock",
			"Chuck jaws and drawbar: no play, guard and interlock work",
			"Emergency stop tested",
		}},
		{Kind: "lathe", Title: "Lathe service", IntervalDays: 90, IntervalHours: 500, Checklist: []string{
			"Drive belts: tension and wear",
			"Slide and gib clearances checked and adjusted",
			"Way-lube lines and metering units flowing",
			"Spindle: listen for noise, check run-out",
			"Electrical cabinet cleaned, filters and fans checked",
		}},
		{Kind: "vmc", Title: "Weekly VMC check", IntervalDays: 7, Checklist: []string{
			"Way-lube tank filled; no lube alarm",
			"Coolant concentration checked with refractometer",
			"Air supply pressure and filter-regulator drained",
			"Chip conveyor and coolant tank screens cleared",
			"Door interlock and emergency stop tested",
		}},
		{Kind: "vmc", Title: "VMC spindle-hours service", IntervalDays: 180, IntervalHours: 1000, Checklist: []string{
			"Spindle taper cleaned; drawbar clamping force checked",
			"Tool changer: alignment and grippers",
			"Axis backlash checked and compensated if needed",
			"Cabinet and spindle-chiller filters cleaned",
			"Control memory backed up",
		}},
		{Kind: "compressor", Title: "Daily compressor check", IntervalDays: 1, Checklist: []string{
			"Receiver and filters drained of condensate",
			"Oil level in the sight glass",
			"Discharge pressure and temperature normal",
		}},
		{Kind: "compressor", Title: "Compressor service", IntervalDays: 180, IntervalHours: 2000, Checklist: []string{
			"Air intake filter cleaned or replaced",
			"Oil and oil filter changed (if the maker's schedule says so)",
			"Separator element pressure drop checked",
			"Belts, couplings and cooler fins checked",
			"Safety valve operation and pressure gauge checked",
		}},
		{Kind: "press", Title: "Daily press check", IntervalDays: 1, Checklist: []string{
			"Guards, light curtain or two-hand control working",
			"Clutch and brake: no overrun at top dead centre",
			"Lubrication points oiled",
			"Air and hydraulic leaks checked",
		}},
		{Kind: "press", Title: "Monthly press service", IntervalDays: 30, Checklist: []string{
			"Brake stopping time checked and recorded",
			"Flywheel and gib clearances",
			"Hydraulic oil level and filter",
			"Electrical controls and limit switches",
		}},
		{Kind: "gauge", Title: "Calibration", Calibration: true, IntervalDays: 365, Checklist: []string{
			"Calibrated against a standard traceable to national standards",
			"Results within the stated tolerance",
			"Calibration status label applied to the instrument",
			"Certificate filed",
		}},
		{Kind: "other", Title: "Monthly general check", IntervalDays: 30, Checklist: []string{
			"Cleaned and inspected for leaks and damage",
			"Lubrication points oiled",
			"Guards and emergency stop working",
		}},
	}
}
