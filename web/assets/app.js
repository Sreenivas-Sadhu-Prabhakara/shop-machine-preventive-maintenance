/* Machine PM Scheduler — the local interface.
 *
 * Every rule lives in the Go package behind /api: what is due, what is late,
 * MTBF and MTTR. This file reads the answers and draws them. Everything the
 * owner typed goes into the page with textContent, never as markup. */
(function () {
  "use strict";

  /* ---------- helpers ---------- */

  function byId(id) { return document.getElementById(id); }
  function el(tag, cls, text) {
    var n = document.createElement(tag);
    if (cls) n.className = cls;
    if (text !== undefined && text !== null) n.textContent = String(text);
    return n;
  }
  function clear(n) { while (n.firstChild) n.removeChild(n.firstChild); }
  function td(text, cls) { return el("td", cls, text); }
  function num(v, places) { return v === undefined || v === null ? "—" : Number(v).toFixed(places === undefined ? 1 : places); }
  function val(id) { return byId(id).value.trim(); }
  function optNum(id) { var v = val(id); return v === "" ? 0 : Number(v); }
  function optPtr(id) { var v = val(id); return v === "" ? null : Number(v); }

  function flash(msg, level) {
    var box = byId("flash");
    box.textContent = msg || "";
    if (level) box.setAttribute("data-level", level); else box.removeAttribute("data-level");
    box.hidden = !msg;
  }
  function fail(err) { flash(err && err.message ? err.message : String(err), "bad"); window.scrollTo(0, 0); }

  function api(method, path, body) {
    var opts = { method: method, headers: {} };
    if (body !== undefined) { opts.headers["Content-Type"] = "application/json"; opts.body = JSON.stringify(body); }
    return fetch(path, opts).then(function (res) {
      return res.json().then(function (payload) {
        if (!res.ok) throw new Error((payload && payload.error) || ("the tool returned " + res.status));
        return payload;
      });
    });
  }

  function button(label, cls, onClick) {
    var b = el("button", "tbtn" + (cls ? " " + cls : ""), label);
    b.type = "button";
    b.addEventListener("click", onClick);
    return b;
  }

  function fillSelect(select, items, keep, placeholder) {
    var prev = keep ? select.value : "";
    clear(select);
    if (placeholder !== undefined) { var o = el("option", null, placeholder); o.value = ""; select.appendChild(o); }
    items.forEach(function (it) { var o = el("option", null, it.label); o.value = it.value; select.appendChild(o); });
    if (prev && items.some(function (it) { return it.value === prev; })) select.value = prev;
  }

  /* ---------- state ---------- */

  var S = null; // the last /api/state

  function assets() { return S ? S.register.assets : []; }
  function asset(id) { return assets().filter(function (a) { return a.id === id; })[0]; }
  function assetLabel(a) { return a ? a.tag + " · " + a.name : "(removed machine)"; }
  function activeAssets() { return assets().filter(function (a) { return !a.retired; }); }
  function plan(id) { return S.register.plans.filter(function (p) { return p.id === id; })[0]; }
  function latestReading(assetId) {
    var best = null;
    S.register.readings.forEach(function (r) { if (r.assetId === assetId && (!best || r.on > best.on)) best = r; });
    return best;
  }

  function load() {
    return api("GET", "api/state").then(function (s) {
      S = s;
      byId("data-file").textContent = s.dataFile;
      byId("s-file").textContent = s.dataFile;
      byId("shop-title").textContent = s.register.settings.shop
        ? "Preventive maintenance at " + s.register.settings.shop
        : "Preventive maintenance for the machines on your shop floor";
      if (!byId("asof").value) byId("asof").value = s.today;
      if (!byId("r-on").value) byId("r-on").value = s.today;
      if (!byId("d-on").value) byId("d-on").value = s.today;
      if (!byId("rel-to").value) byId("rel-to").value = s.today;
      if (!byId("rel-from").value) {
        var d = new Date(s.today + "T00:00:00Z"); d.setUTCMonth(d.getUTCMonth() - 3);
        byId("rel-from").value = d.toISOString().slice(0, 10);
      }
      renderSelects();
      renderAssets();
      renderPlans();
      renderBreakdowns();
      renderSettings();
      renderDoneForm();
      return Promise.all([loadBoard(), loadReliability(), loadHistory()]);
    }).catch(fail);
  }

  function renderSelects() {
    var active = activeAssets().map(function (a) { return { value: a.id, label: assetLabel(a) }; });
    var all = assets().map(function (a) { return { value: a.id, label: assetLabel(a) + (a.retired ? " (retired)" : "") }; });
    fillSelect(byId("a-kind"), S.kinds.map(function (k) { return { value: k, label: k }; }), true);
    fillSelect(byId("r-asset"), active, true, "Choose…");
    fillSelect(byId("p-asset"), active, true, "Choose…");
    fillSelect(byId("b-asset"), all, true, "Choose…");
    fillSelect(byId("h-asset"), all, true, "All machines");
    fillSelect(byId("p-template"), S.templates.map(function (t, i) {
      return { value: String(i), label: t.kind + ": " + t.title };
    }), false, "None");
    fillSelect(byId("d-plan"), S.register.plans.filter(function (p) {
      var a = asset(p.assetId); return a && !a.retired;
    }).map(function (p) { return { value: p.id, label: assetLabel(asset(p.assetId)) + " — " + p.title }; }), true, "Choose…");
  }

  /* ---------- due board ---------- */

  var statusChip = { "overdue": ["red", "Overdue"], "due-soon": ["amber", "Due soon"], "no-meter": ["amber", "No meter reading"], "ok": ["green", "OK"] };

  function countTile(n, label, cls) {
    var c = el("div", "c " + (cls || ""));
    c.appendChild(el("div", "n", n));
    c.appendChild(el("div", "l", label));
    return c;
  }

  function loadBoard() {
    var asOf = byId("asof").value;
    return api("GET", "api/board" + (asOf ? "?asOf=" + encodeURIComponent(asOf) : "")).then(function (b) {
      var counts = byId("board-counts"); clear(counts);
      counts.appendChild(countTile(b.counts.overdue, "Overdue", b.counts.overdue ? "red" : ""));
      counts.appendChild(countTile(b.counts.dueSoon, "Due soon", b.counts.dueSoon ? "amber" : ""));
      counts.appendChild(countTile(b.counts.ok, "On schedule", "green"));
      counts.appendChild(countTile(b.counts.down, "Machines down", b.counts.down ? "red" : ""));
      counts.appendChild(countTile(b.counts.machines, "Machines"));
      var body = byId("board-table").tBodies[0]; clear(body);
      b.rows.forEach(function (r) {
        var tr = el("tr", r.assetDown ? "down" : "");
        var chip = statusChip[r.status] || ["", r.status];
        var c0 = td(); c0.appendChild(el("span", "chip " + chip[0], chip[1])); tr.appendChild(c0);
        var c1 = td(r.assetTag);
        c1.appendChild(el("span", "sub2", r.assetName + (r.critical ? " · critical" : "") + (r.assetDown ? " · DOWN now" : "")));
        tr.appendChild(c1);
        var c2 = td(r.title);
        var every = [];
        if (r.basis !== "hours") every.push("calendar");
        if (r.basis !== "days") every.push("hours");
        c2.appendChild(el("span", "sub2", (r.calibration ? "calibration · " : "") + every.join(" or ")));
        tr.appendChild(c2);
        var c3 = td(r.lastDoneOn || "never");
        if (r.lastDoneHours !== undefined) c3.appendChild(el("span", "sub2", "at " + num(r.lastDoneHours) + " h"));
        tr.appendChild(c3);
        var c4 = td(r.nextOn || "—");
        var subs = [];
        if (r.dueOn) subs.push("date " + r.dueOn);
        if (r.dueHours !== undefined) subs.push("at " + num(r.dueHours) + " h; meter " + num(r.meterHours) + (r.meterEstimated ? " est." : ""));
        if (subs.length) c4.appendChild(el("span", "sub2", subs.join(" · ")));
        tr.appendChild(c4);
        tr.appendChild(td(r.reason));
        var acts = td(null, "acts");
        acts.appendChild(button("Record done", "", function () { openDone(r.planId); }));
        tr.appendChild(acts);
        body.appendChild(tr);
      });
      byId("board-empty").hidden = b.rows.length > 0;
    }).catch(fail);
  }

  /* ---------- machines & readings ---------- */

  function renderAssets() {
    var body = byId("asset-table").tBodies[0]; clear(body);
    assets().forEach(function (a) {
      var tr = el("tr", a.retired ? "retired" : (isDown(a.id) ? "down" : ""));
      tr.appendChild(td(a.tag));
      var c = td(a.name);
      var sub = [a.make, a.model, a.serial ? "s/n " + a.serial : ""].filter(Boolean).join(" ");
      if (a.critical) sub += (sub ? " · " : "") + "critical";
      if (a.retired) sub += (sub ? " · " : "") + "retired";
      if (sub) c.appendChild(el("span", "sub2", sub));
      tr.appendChild(c);
      tr.appendChild(td(a.kind));
      tr.appendChild(td(a.location));
      var lr = latestReading(a.id);
      tr.appendChild(td(lr ? num(lr.hours) : "—", "num"));
      tr.appendChild(td(lr ? lr.on : "—"));
      var acts = td(null, "acts");
      acts.appendChild(button("Edit", "", function () { editAsset(a); }));
      acts.appendChild(button("History", "", function () { showTab("history"); byId("h-asset").value = a.id; loadHistory(); }));
      acts.appendChild(button("Delete", "danger", function () {
        if (!confirm("Delete " + a.tag + "? Its plans and meter readings go too. A machine with history cannot be deleted; retire it instead.")) return;
        api("DELETE", "api/asset?id=" + encodeURIComponent(a.id)).then(function () { flash("Deleted " + a.tag, "ok"); load(); }).catch(fail);
      }));
      tr.appendChild(acts);
      body.appendChild(tr);
    });
    byId("asset-empty").hidden = assets().length > 0;
    renderReadings();
  }

  function renderReadings() {
    var box = byId("readings"); clear(box);
    var id = byId("r-asset").value;
    if (!id) return;
    var rs = S.register.readings.filter(function (r) { return r.assetId === id; })
      .sort(function (x, y) { return x.on < y.on ? 1 : -1; }).slice(0, 12);
    if (!rs.length) { box.appendChild(el("p", "empty", "No readings for this machine yet.")); return; }
    var t = el("table", "breakdown board"); var tb = el("tbody");
    rs.forEach(function (r) {
      var tr = el("tr");
      tr.appendChild(td(r.on)); tr.appendChild(td(num(r.hours) + " h", "num"));
      var acts = td(null, "acts");
      acts.appendChild(button("Delete", "danger", function () {
        api("DELETE", "api/reading?id=" + encodeURIComponent(r.id)).then(load).catch(fail);
      }));
      tr.appendChild(acts); tb.appendChild(tr);
    });
    t.appendChild(tb); box.appendChild(el("h3", "sub", "Recent readings")); box.appendChild(t);
  }

  function isDown(id) { return S.register.breakdowns.some(function (b) { return b.assetId === id && !b.restoredAt; }); }

  function editAsset(a) {
    byId("asset-form-title").textContent = "Edit " + a.tag;
    byId("a-id").value = a.id; byId("a-tag").value = a.tag; byId("a-name").value = a.name; byId("a-kind").value = a.kind;
    byId("a-make").value = a.make; byId("a-model").value = a.model; byId("a-serial").value = a.serial;
    byId("a-location").value = a.location; byId("a-installed").value = a.installedOn;
    byId("a-hpd").value = a.hoursPerDay || ""; byId("a-notes").value = a.notes;
    byId("a-critical").checked = a.critical; byId("a-retired").checked = a.retired;
    byId("a-tag").focus();
  }

  function resetAsset() { byId("asset-form").reset(); byId("a-id").value = ""; byId("asset-form-title").textContent = "Add a machine"; }

  byId("asset-form").addEventListener("submit", function (e) {
    e.preventDefault();
    api("PUT", "api/asset", {
      id: val("a-id"), tag: val("a-tag"), name: val("a-name"), kind: byId("a-kind").value,
      make: val("a-make"), model: val("a-model"), serial: val("a-serial"), location: val("a-location"),
      installedOn: byId("a-installed").value, hoursPerDay: optNum("a-hpd"), notes: val("a-notes"),
      critical: byId("a-critical").checked, retired: byId("a-retired").checked
    }).then(function (a) { flash("Saved " + a.tag, "ok"); resetAsset(); load(); }).catch(fail);
  });
  byId("a-reset").addEventListener("click", resetAsset);

  byId("reading-form").addEventListener("submit", function (e) {
    e.preventDefault();
    api("POST", "api/reading", { assetId: byId("r-asset").value, on: byId("r-on").value, hours: Number(val("r-hours")) })
      .then(function (r) { flash("Logged " + num(r.hours) + " h on " + r.on, "ok"); byId("r-hours").value = ""; load(); }).catch(fail);
  });
  byId("r-asset").addEventListener("change", renderReadings);

  /* ---------- plans ---------- */

  function describeEvery(p) {
    var parts = [];
    if (p.intervalDays) parts.push(p.intervalDays + " days");
    if (p.intervalHours) parts.push(p.intervalHours + " running h");
    return parts.join(" or ");
  }

  function renderPlans() {
    var body = byId("plan-table").tBodies[0]; clear(body);
    S.register.plans.forEach(function (p) {
      var tr = el("tr");
      tr.appendChild(td(assetLabel(asset(p.assetId))));
      var c = td(p.title); if (p.calibration) c.appendChild(el("span", "sub2", "calibration"));
      tr.appendChild(c);
      tr.appendChild(td(describeEvery(p)));
      tr.appendChild(td(p.checklist.length, "num"));
      var acts = td(null, "acts");
      acts.appendChild(button("Edit", "", function () { editPlan(p); }));
      acts.appendChild(button("Delete", "danger", function () {
        if (!confirm("Delete the plan \"" + p.title + "\"? Records already made are kept.")) return;
        api("DELETE", "api/plan?id=" + encodeURIComponent(p.id)).then(function () { flash("Plan deleted", "ok"); load(); }).catch(fail);
      }));
      tr.appendChild(acts);
      body.appendChild(tr);
    });
    byId("plan-empty").hidden = S.register.plans.length > 0;
  }

  function editPlan(p) {
    byId("plan-form-title").textContent = "Edit plan";
    byId("p-id").value = p.id; byId("p-asset").value = p.assetId; byId("p-title").value = p.title;
    byId("p-days").value = p.intervalDays || ""; byId("p-hours").value = p.intervalHours || "";
    byId("p-start").value = p.startOn; byId("p-starth").value = p.startHours || "";
    byId("p-leadd").value = p.leadDays || ""; byId("p-leadh").value = p.leadHours || "";
    byId("p-checklist").value = p.checklist.join("\n"); byId("p-cal").checked = p.calibration;
    byId("p-title").focus();
  }

  function resetPlan() { byId("plan-form").reset(); byId("p-id").value = ""; byId("plan-form-title").textContent = "Add a plan"; }

  byId("p-template").addEventListener("change", function () {
    var t = S.templates[Number(this.value)];
    if (!this.value || !t) return;
    byId("p-title").value = t.title;
    byId("p-days").value = t.intervalDays || "";
    byId("p-hours").value = t.intervalHours || "";
    byId("p-checklist").value = t.checklist.join("\n");
    byId("p-cal").checked = t.calibration;
    flash("Template loaded. Its interval is a placeholder: replace it with the one in your machine maker's manual.", "");
  });

  byId("plan-form").addEventListener("submit", function (e) {
    e.preventDefault();
    api("PUT", "api/plan", {
      id: val("p-id"), assetId: byId("p-asset").value, title: val("p-title"),
      intervalDays: optNum("p-days"), intervalHours: optNum("p-hours"),
      leadDays: optNum("p-leadd"), leadHours: optNum("p-leadh"),
      startOn: byId("p-start").value, startHours: optNum("p-starth"),
      calibration: byId("p-cal").checked,
      checklist: byId("p-checklist").value.split("\n")
    }).then(function (p) { flash("Saved plan " + p.title, "ok"); resetPlan(); load(); }).catch(fail);
  });
  byId("p-reset").addEventListener("click", resetPlan);

  /* ---------- record a PM ---------- */

  function openDone(planId) {
    showTab("done");
    byId("d-plan").value = planId;
    renderDoneForm();
  }

  function renderDoneForm() {
    var box = byId("d-items"); clear(box);
    var p = byId("d-plan").value ? plan(byId("d-plan").value) : null;
    byId("d-cert-field").hidden = !(p && p.calibration);
    byId("d-due").textContent = "";
    if (!p) return;
    var lr = latestReading(p.assetId);
    byId("d-due").textContent = describeEvery(p) + (lr ? " · last meter reading " + num(lr.hours) + " h on " + lr.on : "");
    if (!p.checklist.length) box.appendChild(el("p", "empty", "This plan has no checklist lines."));
    p.checklist.forEach(function (line, i) {
      var item = el("div", "item");
      item.appendChild(el("div", "q", line));
      var ans = el("div", "ans");
      [["ok", "OK"], ["fault", "Fault found"], ["na", "N/A"]].forEach(function (o) {
        var lab = el("label"); var r = el("input"); r.type = "radio"; r.name = "item-" + i; r.value = o[0];
        if (o[0] === "ok") r.checked = true;
        lab.appendChild(r); lab.appendChild(document.createTextNode(" " + o[1])); ans.appendChild(lab);
      });
      var note = el("input"); note.type = "text"; note.placeholder = "What was found / done"; note.maxLength = 200;
      note.setAttribute("aria-label", "Note for " + line); note.id = "item-note-" + i;
      ans.appendChild(note);
      item.appendChild(ans);
      box.appendChild(item);
    });
  }
  byId("d-plan").addEventListener("change", renderDoneForm);

  byId("done-form").addEventListener("submit", function (e) {
    e.preventDefault();
    var p = plan(byId("d-plan").value);
    if (!p) { fail(new Error("Choose the PM that was done")); return; }
    var items = p.checklist.map(function (line, i) {
      var picked = document.querySelector("input[name='item-" + i + "']:checked");
      return { item: line, result: picked ? picked.value : "", note: byId("item-note-" + i).value.trim() };
    });
    api("POST", "api/pm-done", {
      planId: p.id, doneOn: byId("d-on").value, doneBy: val("d-by"), durationMin: optNum("d-min"),
      meterHours: optPtr("d-meter"), items: items, notes: val("d-notes"), certificateRef: val("d-cert")
    }).then(function (rec) {
      flash("Recorded " + rec.title + (rec.onTime ? " — on time" : " — late") + (rec.faults ? ", " + rec.faults + " fault(s) noted" : ""), rec.onTime ? "ok" : "");
      byId("d-meter").value = ""; byId("d-notes").value = ""; byId("d-cert").value = ""; byId("d-min").value = "";
      load();
    }).catch(fail);
  });

  /* ---------- breakdowns ---------- */

  function hoursBetween(a, b) {
    var ms = new Date(b + ":00Z") - new Date(a + ":00Z");
    return ms / 36e5;
  }

  function renderBreakdowns() {
    var body = byId("bd-table").tBodies[0]; clear(body);
    var list = S.register.breakdowns.slice().sort(function (x, y) {
      if (!x.restoredAt !== !y.restoredAt) return x.restoredAt ? 1 : -1; // open ones first
      return x.failedAt < y.failedAt ? 1 : -1;
    });
    list.forEach(function (b) {
      var tr = el("tr", b.restoredAt ? "" : "down");
      tr.appendChild(td(assetLabel(asset(b.assetId))));
      tr.appendChild(td(b.failedAt.replace("T", " ")));
      tr.appendChild(td(b.restoredAt ? b.restoredAt.replace("T", " ") : "still down"));
      tr.appendChild(td(b.restoredAt ? num(hoursBetween(b.failedAt, b.restoredAt), 2) : "—", "num"));
      var c = td(b.symptom);
      var sub = [b.cause ? "cause: " + b.cause : "", b.action ? "action: " + b.action : "", b.by ? "by " + b.by : ""].filter(Boolean).join(" · ");
      if (sub) c.appendChild(el("span", "sub2", sub));
      tr.appendChild(c);
      var acts = td(null, "acts");
      acts.appendChild(button(b.restoredAt ? "Edit" : "Mark restored", "", function () { editBreakdown(b); }));
      acts.appendChild(button("Delete", "danger", function () {
        if (!confirm("Delete this breakdown record? It is maintenance history; delete it only if it was entered by mistake.")) return;
        api("DELETE", "api/breakdown?id=" + encodeURIComponent(b.id)).then(function () { flash("Deleted", "ok"); load(); }).catch(fail);
      }));
      tr.appendChild(acts);
      body.appendChild(tr);
    });
    byId("bd-empty").hidden = list.length > 0;
  }

  function editBreakdown(b) {
    byId("bd-form-title").textContent = b.restoredAt ? "Edit breakdown" : "Close out breakdown";
    byId("b-id").value = b.id; byId("b-asset").value = b.assetId; byId("b-failed").value = b.failedAt;
    byId("b-restored").value = b.restoredAt; byId("b-symptom").value = b.symptom; byId("b-cause").value = b.cause;
    byId("b-action").value = b.action; byId("b-by").value = b.by;
    byId("b-meter").value = b.meterHours === undefined ? "" : b.meterHours;
    if (!b.restoredAt) byId("b-restored").focus();
  }

  function resetBreakdown() { byId("bd-form").reset(); byId("b-id").value = ""; byId("bd-form-title").textContent = "Log a breakdown"; }

  byId("bd-form").addEventListener("submit", function (e) {
    e.preventDefault();
    var body = {
      id: val("b-id"), assetId: byId("b-asset").value, failedAt: byId("b-failed").value, restoredAt: byId("b-restored").value,
      symptom: val("b-symptom"), cause: val("b-cause"), action: val("b-action"), by: val("b-by")
    };
    var m = optPtr("b-meter"); if (m !== null) body.meterHours = m;
    api("PUT", "api/breakdown", body).then(function (b) {
      flash(b.restoredAt ? "Breakdown closed out" : "Breakdown logged — machine shown as down", "ok");
      resetBreakdown(); load();
    }).catch(fail);
  });
  byId("b-reset").addEventListener("click", resetBreakdown);

  /* ---------- reliability ---------- */

  function loadReliability() {
    var q = "?from=" + encodeURIComponent(byId("rel-from").value) + "&to=" + encodeURIComponent(byId("rel-to").value);
    return api("GET", "api/reliability" + q).then(function (rep) {
      var s = rep.shop;
      var box = byId("rel-shop"); clear(box);
      box.appendChild(countTile(s.failures, "Failures, " + rep.period.days + " days", s.failures ? "amber" : ""));
      box.appendChild(countTile(num(s.mtbfHours), "Shop MTBF (h)"));
      box.appendChild(countTile(num(s.mttrHours, 2), "Shop MTTR (h)"));
      box.appendChild(countTile(num(s.downtimeHours), "Hours down"));
      box.appendChild(countTile(s.pmCompliancePct === undefined ? "—" : num(s.pmCompliancePct, 0) + "%", "PM on time", "green"));
      var body = byId("rel-table").tBodies[0]; clear(body);
      rep.machines.forEach(function (m) {
        var tr = el("tr", m.stillDown ? "down" : "");
        var c = td(m.assetTag); c.appendChild(el("span", "sub2", m.assetName + (m.stillDown ? " · still down" : ""))); tr.appendChild(c);
        tr.appendChild(td(m.failures, "num"));
        var oh = td(num(m.operatingHours), "num"); oh.appendChild(el("span", "sub2", m.basis === "meter" ? "meter" : "sched.")); tr.appendChild(oh);
        tr.appendChild(td(num(m.downtimeHours), "num"));
        tr.appendChild(td(num(m.mtbfHours), "num"));
        tr.appendChild(td(num(m.mttrHours, 2), "num"));
        tr.appendChild(td(m.availabilityPct === undefined ? "—" : num(m.availabilityPct, 1) + "%", "num"));
        tr.appendChild(td(m.pmDone ? m.pmOnTime + " of " + m.pmDone : "—", "num"));
        body.appendChild(tr);
      });
    }).catch(fail);
  }
  byId("rel-from").addEventListener("change", loadReliability);
  byId("rel-to").addEventListener("change", loadReliability);

  /* ---------- history ---------- */

  function loadHistory() {
    var id = byId("h-asset").value;
    byId("h-csv").href = "api/history.csv" + (id ? "?asset=" + encodeURIComponent(id) : "");
    var head = byId("h-head"); clear(head);
    var a = id ? asset(id) : null;
    var shop = S && S.register.settings.shop;
    if (a) {
      head.appendChild(el("strong", null, assetLabel(a)));
      var lr = latestReading(a.id);
      head.appendChild(document.createTextNode(" — " + [a.kind, a.make, a.model, a.serial ? "s/n " + a.serial : "", a.location,
        a.installedOn ? "installed " + a.installedOn : "", lr ? "meter " + num(lr.hours) + " h on " + lr.on : ""].filter(Boolean).join(" · ") +
        (shop ? " · " + shop : "")));
    } else if (shop) {
      head.appendChild(el("strong", null, shop));
    }
    return api("GET", "api/history" + (id ? "?asset=" + encodeURIComponent(id) : "")).then(function (rows) {
      var body = byId("h-table").tBodies[0]; clear(body);
      rows.forEach(function (h) {
        var tr = el("tr");
        tr.appendChild(td(h.when.replace("T", " ")));
        tr.appendChild(td(h.kind));
        tr.appendChild(td(h.assetTag));
        tr.appendChild(td(h.title));
        tr.appendChild(td(h.detail));
        tr.appendChild(td(h.meterHours === undefined ? "" : num(h.meterHours), "num"));
        tr.appendChild(td(h.by));
        tr.appendChild(td(h.hours ? num(h.hours, 2) : "", "num"));
        tr.appendChild(td(h.outcome));
        var acts = td(null, "acts");
        if (h.kind !== "Breakdown") {
          acts.appendChild(button("Delete", "danger", function () {
            if (!confirm("Delete this PM record? It is audit evidence; delete it only if it was entered by mistake.")) return;
            api("DELETE", "api/record?id=" + encodeURIComponent(h.id)).then(function () { flash("Deleted", "ok"); load(); }).catch(fail);
          }));
        }
        tr.appendChild(acts);
        body.appendChild(tr);
      });
      byId("h-empty").hidden = rows.length > 0;
    }).catch(fail);
  }
  byId("h-asset").addEventListener("change", loadHistory);
  byId("h-print").addEventListener("click", function () { window.print(); });

  /* ---------- settings ---------- */

  function renderSettings() {
    var s = S.register.settings;
    byId("s-shop").value = s.shop; byId("s-leadd").value = s.leadDays;
    byId("s-leadh").value = s.leadHours; byId("s-hpd").value = s.hoursPerDay;
  }

  byId("settings-form").addEventListener("submit", function (e) {
    e.preventDefault();
    api("PUT", "api/settings", { shop: val("s-shop"), leadDays: optNum("s-leadd"), leadHours: optNum("s-leadh"), hoursPerDay: optNum("s-hpd") })
      .then(function () { flash("Settings saved", "ok"); load(); }).catch(fail);
  });

  /* ---------- tabs ---------- */

  function showTab(name) {
    document.querySelectorAll("[data-tab]").forEach(function (b) { b.setAttribute("aria-pressed", String(b.getAttribute("data-tab") === name)); });
    document.querySelectorAll(".panel").forEach(function (p) { p.hidden = p.id !== "panel-" + name; });
    flash("");
  }
  document.querySelectorAll("[data-tab]").forEach(function (b) {
    b.addEventListener("click", function () { showTab(b.getAttribute("data-tab")); });
  });
  byId("asof").addEventListener("change", loadBoard);

  load();
})();
