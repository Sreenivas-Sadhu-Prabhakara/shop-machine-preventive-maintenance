package main

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strings"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/shop-machine-preventive-maintenance/internal/pm"
)

// maxBodyBytes caps every request body; the interface never sends anything large.
const maxBodyBytes = 1 << 20

// Server wires the local web interface and the JSON API over one Store.
// Everything is same-origin and nothing is fetched from anywhere else.
type Server struct {
	store *Store
	ui    fs.FS
	mux   *http.ServeMux
	now   func() time.Time // the clock, replaceable in tests
}

// NewServer builds the router.
func NewServer(store *Store, ui fs.FS) *Server {
	s := &Server{store: store, ui: ui, mux: http.NewServeMux(), now: time.Now}
	s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.Handle("GET /", http.FileServerFS(s.ui))

	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("GET /api/board", s.handleBoard)
	s.mux.HandleFunc("GET /api/reliability", s.handleReliability)
	s.mux.HandleFunc("GET /api/history", s.handleHistory)
	s.mux.HandleFunc("GET /api/history.csv", s.handleHistoryCSV)
	s.mux.HandleFunc("GET /api/assets.csv", s.handleAssetsCSV)

	s.mux.HandleFunc("PUT /api/asset", write(s, func(reg *pm.Register, in pm.Asset, _ string) (any, error) { return reg.PutAsset(in) }))
	s.mux.HandleFunc("PUT /api/plan", write(s, func(reg *pm.Register, in pm.Plan, today string) (any, error) { return reg.PutPlan(in, today) }))
	s.mux.HandleFunc("POST /api/reading", write(s, func(reg *pm.Register, in pm.Reading, _ string) (any, error) { return reg.AddReading(in) }))
	s.mux.HandleFunc("POST /api/pm-done", write(s, func(reg *pm.Register, in pm.Completion, _ string) (any, error) { return reg.CompletePM(in) }))
	s.mux.HandleFunc("PUT /api/breakdown", write(s, func(reg *pm.Register, in pm.Breakdown, _ string) (any, error) { return reg.PutBreakdown(in) }))
	s.mux.HandleFunc("PUT /api/settings", write(s, func(reg *pm.Register, in pm.Settings, _ string) (any, error) {
		if err := pm.ValidateSettings(in); err != nil {
			return nil, err
		}
		reg.Settings = in
		reg.Normalise()
		return reg.Settings, nil
	}))

	s.mux.HandleFunc("DELETE /api/asset", s.remove((*pm.Register).DeleteAsset))
	s.mux.HandleFunc("DELETE /api/plan", s.remove((*pm.Register).DeletePlan))
	s.mux.HandleFunc("DELETE /api/reading", s.remove((*pm.Register).DeleteReading))
	s.mux.HandleFunc("DELETE /api/record", s.remove((*pm.Register).DeleteRecord))
	s.mux.HandleFunc("DELETE /api/breakdown", s.remove((*pm.Register).DeleteBreakdown))
}

func (s *Server) today() string { return pm.FormatDate(s.now()) }

// ---------- reads ----------

type stateResponse struct {
	Today     string        `json:"today"`
	DataFile  string        `json:"dataFile"`
	Register  *pm.Register  `json:"register"`
	Templates []pm.Template `json:"templates"`
	Kinds     []string      `json:"kinds"`
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	// The register is encoded inside the read lock so no write can race it.
	s.store.Read(func(reg *pm.Register) {
		writeJSON(w, http.StatusOK, stateResponse{
			Today: s.today(), DataFile: s.store.Path(), Register: reg,
			Templates: pm.Templates(), Kinds: pm.Kinds,
		})
	})
}

type boardResponse struct {
	AsOf   string         `json:"asOf"`
	Rows   []pm.DueRow    `json:"rows"`
	Counts pm.BoardCounts `json:"counts"`
}

func (s *Server) handleBoard(w http.ResponseWriter, r *http.Request) {
	asOf, err := s.dateParam(r, "asOf", s.today())
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	out := boardResponse{AsOf: asOf}
	s.store.Read(func(reg *pm.Register) {
		out.Rows = reg.Board(asOf)
		out.Counts = reg.Count(out.Rows)
	})
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleReliability(w http.ResponseWriter, r *http.Request) {
	today := s.today()
	to, err := s.dateParam(r, "to", today)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	from, err := s.dateParam(r, "from", pm.FormatDate(s.now().AddDate(0, -3, 0)))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var out pm.ReliabilityReport
	s.store.Read(func(reg *pm.Register) {
		out, err = reg.ReliabilityFor(from, to, pm.FormatStamp(s.now()))
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleHistory(w http.ResponseWriter, r *http.Request) {
	var out []pm.HistoryEntry
	s.store.Read(func(reg *pm.Register) { out = reg.History(r.URL.Query().Get("asset")) })
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleHistoryCSV(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="maintenance-history.csv"`)
	// An export cannot change the data file; a failed write can only stop.
	s.store.Read(func(reg *pm.Register) { _ = pm.WriteHistoryCSV(w, reg.History(r.URL.Query().Get("asset"))) })
}

func (s *Server) handleAssetsCSV(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="asset-register.csv"`)
	s.store.Read(func(reg *pm.Register) { _ = pm.WriteAssetsCSV(w, reg) })
}

// ---------- writes ----------

// write decodes a JSON body into T, applies fn under the store's write lock
// and saves. fn validates before it changes anything, so a refused edit
// leaves both memory and the file untouched.
func write[T any](s *Server, fn func(reg *pm.Register, in T, today string) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in T
		if err := decodeBody(r, &in); err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		var out any
		if err := s.store.Write(func(reg *pm.Register) error {
			var err error
			out, err = fn(reg, in, s.today())
			return err
		}); err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		writeJSON(w, http.StatusOK, out)
	}
}

func (s *Server) remove(fn func(*pm.Register, string) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimSpace(r.URL.Query().Get("id"))
		if err := s.store.Write(func(reg *pm.Register) error { return fn(reg, id) }); err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"removed": id})
	}
}

// ---------- plumbing ----------

func (s *Server) dateParam(r *http.Request, name, fallback string) (string, error) {
	raw := strings.TrimSpace(r.URL.Query().Get(name))
	if raw == "" {
		return fallback, nil
	}
	t, err := pm.ParseDate(raw)
	if err != nil {
		return "", fmt.Errorf("%s: %w", name, err)
	}
	return pm.FormatDate(t), nil
}

func decodeBody(r *http.Request, target any) error {
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("could not read the request: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
