# Shop Machine Preventive-Maintenance Scheduler

A free, single-binary preventive-maintenance (PM) scheduler for small factories. It keeps a register of every machine, schedules PM by **calendar days or running hours** (or whichever comes first), takes the **checklist** when the work is done, shows **what is due today**, logs **breakdowns**, and works out each machine's **MTBF and MTTR** from what was logged.

Part of [Open MSME](https://sreenivas-sadhu-prabhakara.github.io/openmsme/) — free, open-source tools for micro and small businesses in India and the Philippines. Explainer: <https://sreenivas-sadhu-prabhakara.github.io/shop-machine-preventive-maintenance/>

## What it does

- **Machine register** — asset number, name, kind (lathe, VMC, compressor, press, gauge, other), make, model, serial, location, install date, critical flag, planned running hours a day. Retiring a machine takes it off the board and keeps its history; a machine with history cannot be deleted.
- **PM plans** — every *N* days, every *N* running hours, or both (whichever comes first), each with its own checklist and optional due-soon windows. The next due point counts from the last actual completion (a floating schedule). Templates for lathes, VMCs, compressors, presses, gauges and general equipment fill in a starting checklist.
- **Hour-meter readings** — readings must count up (a backwards reading is refused). Between readings the meter is carried forward at the machine's recent run rate (last 90 days) and labelled *estimated*, and hours PMs get a projected due date.
- **Due board** — overdue, due soon, missing a meter reading, then on schedule; critical machines first; machines currently down highlighted. Look ahead by changing the as-of date.
- **PM records** — every checklist line answered OK / fault / n/a (a fault needs a note), with who, when, meter reading, time taken, notes and — for calibrations — the certificate reference. Each record is marked on time or late against the due date or due meter reading it was measured against.
- **Breakdown log** — failed at, back in production at, meter, symptom, root cause, action, repaired by. One open breakdown per machine.
- **MTBF / MTTR / availability** per machine and for the shop, over any period, worst actors first, with PM on-time compliance:
  - MTBF = running hours ÷ failures that started in the period
  - MTTR = hours from failure to back-in-production ÷ repairs completed
  - availability = MTBF ÷ (MTBF + MTTR)
  - running hours come from the hour meter when readings sit on or before the first day and on or after the last; otherwise planned hours a day × days, less downtime (labelled *scheduled*, an approximation)
- **Machine history card** — every PM, calibration and breakdown for one machine or the whole shop, printable, and as CSV. The asset register also exports as CSV.

## Who it's for

Small factories and job shops in India and the Philippines running lathes, VMCs, compressors and presses on "fix it when it breaks" maintenance, with a paper PM chart on the wall, and those preparing for (or holding) ISO 9001 certification who need a maintenance history an auditor can read.

## The named rules it implements

| Rule | Instrument | How the tool supports it |
| --- | --- | --- |
| Determine, provide and maintain the infrastructure (including equipment) needed for operations | ISO 9001:2015, clause 7.1.3 Infrastructure | Machine register, PM plans, due board, completed-PM records with checklists |
| Measuring equipment calibrated or verified at specified intervals against traceable standards, status identified, records retained | ISO 9001:2015, clause 7.1.5 Monitoring and measuring resources (7.1.5.2 Measurement traceability) | Gauges on the register; calibration plans; a calibration record requires the certificate reference; the gauge template checklist covers traceability and status labelling |
| Documented information retained as evidence and protected from unintended alteration | ISO 9001:2015, clause 7.5 Documented information | Records keep their own copy of the plan title and due point; machines with history cannot be deleted; history card and CSV export |

The catalog entry for this tool cites "clause 7.1.5 maintenance evidence". Strictly, maintenance of production machines falls under **7.1.3**, and 7.1.5 covers measuring instruments; the tool covers both and says so rather than repeat the shorthand.

**Statutory inspections** (pressure vessels and air receivers, lifting machines and tackle) are set by state factory rules in India and by DOLE's occupational safety and health standards in the Philippines. This tool ships **no statutory interval or section number** — add each inspection as a calendar plan with the interval your inspector or the current rules give you (*check current rules*).

| Default | Value | Basis |
| --- | --- | --- |
| Due-soon window, calendar | 7 days | This tool's convention; editable in Settings and per plan |
| Due-soon window, hours | 50 running hours | This tool's convention; editable in Settings and per plan |
| Planned running hours a day | 8 | This tool's convention; editable in Settings and per machine; only used for MTBF when no meter readings cover the period |
| Run-rate window | 90 days of readings | This tool's convention |
| Template intervals | e.g. weekly, 500 h, 1000 h | **Placeholders.** Use the interval in the machine maker's manual |

## Install and run

One binary, nothing outside the Go standard library. With Go 1.25 or later:

```sh
go build -o shop-machine-preventive-maintenance .
./shop-machine-preventive-maintenance
# or: go run .

# choose a different port or data file
./shop-machine-preventive-maintenance -addr 127.0.0.1:8137 -data ~/pm.json
```

Then open <http://127.0.0.1:8080/>.

| Flag | Default | Meaning |
| --- | --- | --- |
| `-addr` | `127.0.0.1:8080` | Address to listen on. Loopback only, so the tool is not reachable from your network. |
| `-data` | `./shop-machine-preventive-maintenance-data.json` | Path to the local data file. |

Checks: `gofmt -l .` (empty), `go vet ./...`, `go test ./...`.

Layout: `main.go` (flags), `server.go` (stdlib `net/http` JSON API + embedded `web/`), `store.go` (one JSON file, atomic owner-only write), `internal/pm/` (pure logic and tests), `web/` (the interface), `docs/` (the GitHub Pages explainer).

Your data lives in the one JSON file named by `-data`. Back it up by copying that file. The tool makes no outbound network call of any kind — no account, no telemetry, no update check, no third-party script or font.

## Scope and accuracy

- **It does not decide your PM intervals.** Template intervals are placeholders; the machine maker's manual and your own breakdown history should set them.
- **Floating schedule only.** The next PM counts from when the last one was done. Fixed-calendar schedules (always the 1st of the month regardless) are not modelled.
- **Scheduled-basis MTBF is approximate.** Without meter readings either side of the period, running hours are planned hours a day × days, less *all* downtime — including downtime outside shift hours, which understates running hours. Log meter readings at the start and end of each month for real running time.
- **MTBF is not shown when there were no failures** in the period: there is nothing to divide by, and "infinite" would mislead.
- **Meter estimates** assume the recent run rate continues. They are labelled *est.* everywhere; a fresh reading replaces them. A replaced meter is not modelled: a reading lower than an earlier one is refused.
- **Times have no time zone.** Breakdown times are wall-clock times; India and the Philippines have no daylight saving, so durations are exact.
- **Not in scope:** spare-parts inventory, purchase orders, repair or labour cost, work-order dispatch to a team, multi-user access, sign-off signatures, photo attachments.
- **Not a certification.** The tool keeps the records; your certification body decides whether they are sufficient evidence. It is not legal advice.

MIT licensed.
