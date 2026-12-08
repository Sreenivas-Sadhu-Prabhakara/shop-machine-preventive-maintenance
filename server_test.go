package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/shop-machine-preventive-maintenance/internal/pm"
)

type harness struct {
	t    *testing.T
	srv  *httptest.Server
	path string
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	path := filepath.Join(t.TempDir(), "pm-data.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	ui := fstest.MapFS{"index.html": {Data: []byte("<title>PM</title>")}}
	s := NewServer(store, ui)
	s.now = func() time.Time { return time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC) }
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	return &harness{t: t, srv: srv, path: path}
}

func (h *harness) do(method, path, body string, out any) int {
	h.t.Helper()
	req, err := http.NewRequest(method, h.srv.URL+path, strings.NewReader(body))
	if err != nil {
		h.t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			h.t.Fatalf("%s %s: %v in %s", method, path, err, raw)
		}
	}
	return resp.StatusCode
}

func TestEndToEndFlow(t *testing.T) {
	h := newHarness(t)

	var asset struct{ ID string }
	if code := h.do("PUT", "/api/asset", `{"tag":"VMC-01","name":"Vertical machining centre","kind":"vmc","critical":true}`, &asset); code != 200 || asset.ID == "" {
		t.Fatalf("put asset: %d %+v", code, asset)
	}
	if code := h.do("POST", "/api/reading", `{"assetId":"`+asset.ID+`","on":"2026-01-01","hours":1000}`, nil); code != 200 {
		t.Fatalf("reading: %d", code)
	}
	if code := h.do("POST", "/api/reading", `{"assetId":"`+asset.ID+`","on":"2026-02-01","hours":1310}`, nil); code != 200 {
		t.Fatalf("reading: %d", code)
	}

	var plan struct {
		ID         string
		StartOn    string
		StartHours float64
	}
	if code := h.do("PUT", "/api/plan", `{"assetId":"`+asset.ID+`","title":"500 h service","intervalHours":500,"startOn":"2026-01-01","checklist":["Spindle taper","Lube"]}`, &plan); code != 200 {
		t.Fatalf("plan: %d", code)
	}
	if plan.StartHours != 1000 {
		t.Fatalf("plan should take the meter on its start date: %+v", plan)
	}

	// 1 March: estimated 1310 + 10 h/day x 28 days = 1590, past the 1500 due point.
	var board boardResponse
	if code := h.do("GET", "/api/board", "", &board); code != 200 {
		t.Fatalf("board: %d", code)
	}
	if board.AsOf != "2026-03-01" || len(board.Rows) != 1 || board.Rows[0].Status != "overdue" || board.Counts.Overdue != 1 {
		t.Fatalf("board: %+v", board)
	}

	var errOut map[string]string
	if code := h.do("POST", "/api/pm-done", `{"planId":"`+plan.ID+`","doneOn":"2026-03-01","doneBy":"Ravi","meterHours":1580,"items":[{"item":"Lube","result":"ok"}]}`, &errOut); code != 400 || !strings.Contains(errOut["error"], "Spindle taper") {
		t.Fatalf("an unanswered checklist line must be refused: %d %v", code, errOut)
	}
	var rec struct {
		OnTime bool
		ID     string
	}
	if code := h.do("POST", "/api/pm-done", `{"planId":"`+plan.ID+`","doneOn":"2026-03-01","doneBy":"Ravi","meterHours":1580,"durationMin":90,"items":[{"item":"Lube","result":"ok"},{"item":"Spindle taper","result":"ok"}]}`, &rec); code != 200 || rec.OnTime {
		t.Fatalf("pm-done: %d %+v", code, rec)
	}

	var bd struct{ ID string }
	if code := h.do("PUT", "/api/breakdown", `{"assetId":"`+asset.ID+`","failedAt":"2026-02-10T09:00","restoredAt":"2026-02-10T15:00","symptom":"ATC jam","cause":"Gripper spring","action":"Spring replaced","by":"Ravi"}`, &bd); code != 200 {
		t.Fatalf("breakdown: %d", code)
	}

	var rel struct {
		Machines []struct {
			Failures  int
			MTTRHours *float64
			Basis     string
		}
	}
	if code := h.do("GET", "/api/reliability?from=2026-02-01&to=2026-02-28", "", &rel); code != 200 || rel.Machines[0].Failures != 1 || *rel.Machines[0].MTTRHours != 6 {
		t.Fatalf("reliability: %d %+v", code, rel)
	}
	if code := h.do("GET", "/api/reliability?from=2026-03-01&to=2026-02-01", "", nil); code != 400 {
		t.Fatalf("reversed period: %d", code)
	}

	var hist []struct{ Kind string }
	if code := h.do("GET", "/api/history?asset="+asset.ID, "", &hist); code != 200 || len(hist) != 2 || hist[0].Kind != "PM" {
		t.Fatalf("history: %+v", hist)
	}

	resp, err := http.Get(h.srv.URL + "/api/history.csv")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(raw), "Breakdown,VMC-01") || !strings.HasPrefix(resp.Header.Get("Content-Disposition"), "attachment") {
		t.Fatalf("csv: %s", raw)
	}

	// Everything was saved, owner-only, and reloads.
	info, err := os.Stat(h.path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("data file mode %v", info.Mode().Perm())
	}
	again, err := OpenStore(h.path)
	if err != nil {
		t.Fatal(err)
	}
	var n int
	again.Read(func(reg *pm.Register) { n = len(reg.Records) + len(reg.Breakdowns) + len(reg.Readings) })
	if n != 5 { // 1 record, 1 breakdown, 3 readings (two logged, one from the PM)
		t.Fatalf("reloaded %d items", n)
	}
}

func TestRefusalsLeaveFileUntouchedAndDeletes(t *testing.T) {
	h := newHarness(t)
	if code := h.do("PUT", "/api/asset", `{"tag":""}`, nil); code != 400 {
		t.Fatalf("empty tag: %d", code)
	}
	if _, err := os.Stat(h.path); !os.IsNotExist(err) {
		t.Fatal("a refused edit must not create the data file")
	}
	if code := h.do("PUT", "/api/asset", `{"tag":"X","bogus":1}`, nil); code != 400 {
		t.Fatalf("unknown field: %d", code)
	}
	var a struct{ ID string }
	h.do("PUT", "/api/asset", `{"tag":"PRS-01"}`, &a)
	var p struct{ ID string }
	h.do("PUT", "/api/plan", `{"assetId":"`+a.ID+`","title":"Daily","intervalDays":1}`, &p)
	if code := h.do("DELETE", "/api/plan?id="+p.ID, "", nil); code != 200 {
		t.Fatalf("delete plan: %d", code)
	}
	if code := h.do("DELETE", "/api/plan?id="+p.ID, "", nil); code != 400 {
		t.Fatalf("delete twice: %d", code)
	}
	if code := h.do("DELETE", "/api/asset?id="+a.ID, "", nil); code != 200 {
		t.Fatalf("delete asset: %d", code)
	}
	if code := h.do("GET", "/api/board?asOf=03/01/2026", "", nil); code != 400 {
		t.Fatalf("bad date: %d", code)
	}
}

func TestSettingsAndState(t *testing.T) {
	h := newHarness(t)
	if code := h.do("PUT", "/api/settings", `{"shop":"Sri Tools","leadDays":14,"leadHours":25,"hoursPerDay":30}`, nil); code != 400 {
		t.Fatalf("30 h a day: %d", code)
	}
	if code := h.do("PUT", "/api/settings", `{"shop":"Sri Tools","leadDays":14,"leadHours":25,"hoursPerDay":16}`, nil); code != 200 {
		t.Fatalf("settings: %d", code)
	}
	var st struct {
		Today    string
		DataFile string
		Register struct {
			Settings struct{ Shop string }
			Assets   []any
		}
		Templates []any
	}
	if code := h.do("GET", "/api/state", "", &st); code != 200 {
		t.Fatalf("state: %d", code)
	}
	if st.Today != "2026-03-01" || st.Register.Settings.Shop != "Sri Tools" || st.Register.Assets == nil || len(st.Templates) == 0 || st.DataFile != h.path {
		t.Fatalf("state: %+v", st)
	}
}

func TestStaticAndHeaders(t *testing.T) {
	h := newHarness(t)
	resp, err := http.Get(h.srv.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(body), "<title>PM</title>") || resp.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("static: %s %v", body, resp.Header)
	}
}

func TestCorruptDataFileIsReported(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bad.json")
	os.WriteFile(path, []byte("{not json"), 0o600)
	if _, err := OpenStore(path); err == nil {
		t.Fatal("a corrupt data file must be reported, not silently replaced")
	}
}
