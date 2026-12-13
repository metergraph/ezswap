// An agent's runs, as three answers, all in one measure: how often a model
// did what the recording did.
//   1. Which model?  Runs done the same way, one row per model, and the
//      recording's own model run again as the last row.
//   2. Where?  For the chosen model, turns it did the same at, by what the
//      recording did there.
//   3. Show me.  One run: the recording beside the chosen model, turn by turn.
// Green is the share that matched. ezswapRuns draws into `app`.
function ezswapRuns(app, R) {
  "use strict";
  var countText = false, selectedRun = 0;
  var models = R.arms.filter(function (a) { return !a.rerun; });
  var rerun = R.arms.filter(function (a) { return a.rerun; })[0] || null;
  var total = R.runs.length;

  function el(tag, cls, text) { var n = document.createElement(tag); if (cls) n.className = cls; if (text != null) n.textContent = text; return n; }
  function usd(v) { return v == null ? "" : "$" + (v < 0.01 ? v.toFixed(4) : v.toFixed(3)); }
  function toolName(call) { return call.tool.split("#")[0]; }
  function args(raw) {
    if (raw === null || typeof raw !== "object" || Array.isArray(raw)) return JSON.stringify(raw);
    return Object.keys(raw).map(function (k) { return k + ": " + JSON.stringify(raw[k]); }).join(", ");
  }
  // Did the model do the same at this turn? null: nothing to compare.
  function same(turn, arm) {
    var a = turn.arms[arm];
    if (!a || a.kind === "none" || a.kind === "unjudged") return null;
    if (a.kind === "text") return !countText;
    return a.kind === "same";
  }
  function incomplete(run, arm) {
    return !run.turns.length || run.turns.some(function (t) { return !t.arms[arm] || t.arms[arm].kind === "none"; });
  }
  function missing(arm) { return R.runs.filter(function (r) { return incomplete(r, arm); }).length; }
  function modelName(label, n) { return n ? label + " (" + n + " incomplete)" : label; }
  // Runs where every compared turn was the same.
  function runsSame(arm) {
    return R.runs.filter(function (run) { return !incomplete(run, arm) && run.turns.every(function (t) { return same(t, arm) !== false; }); }).length;
  }
  function differs(run, arm) { return run.turns.some(function (t) { return same(t, arm) === false; }); }
  // The mean cost of a run on this arm, over runs where every turn has one.
  function runCost(arm) {
    var sum = 0, n = 0;
    R.runs.forEach(function (run) {
      var c = 0, ok = !incomplete(run, arm);
      run.turns.forEach(function (t) { var a = t.arms[arm]; if (a && a.costUsd != null) c += a.costUsd; else ok = false; });
      if (ok) { sum += c; n++; }
    });
    return n ? sum / n : null;
  }
  // Turns by what the recording did there: {action: {same, of}}, and the order.
  function byAction(arm) {
    var seen = {}, order = [];
    R.runs.forEach(function (run) {
      run.turns.forEach(function (t) {
        var s = same(t, arm); if (s === null) return;
        var action = t.recorded.calls.length ? toolName(t.recorded.calls[0]) : "answer";
        if (!seen[action]) { seen[action] = { action: action, same: 0, of: 0 }; order.push(action); }
        seen[action].of++; if (s) seen[action].same++;
      });
    });
    return { seen: seen, list: order.map(function (k) { return seen[k]; }) };
  }
  function bar(sameN, of, quiet) {
    var track = el("div", "rv-track" + (quiet ? " rv-quiet" : "")), fill = el("div", "rv-fill");
    fill.style.width = (of ? 100 * sameN / of : 0) + "%"; track.appendChild(fill);
    return track;
  }
  function count(sameN, of) { var n = el("div", "rv-n"); n.appendChild(el("b", "", String(sameN))); n.appendChild(document.createTextNode(" of " + of)); return n; }

  var baseCost = rerun ? runCost(rerun.id) : null;
  function ranked() {
    return models.map(function (m) {
      var cost = runCost(m.id);
      return { arm: m, on: runsSame(m.id), missing: missing(m.id), cost: cost, change: baseCost && cost != null ? cost / baseCost - 1 : null };
    }).sort(function (a, b) { return b.on - a.on || a.missing - b.missing; });
  }
  var chosen = ranked()[0].arm;

  var root = el("div", "rv"), list = el("div", "rv-models"), foot = el("div", "rv-foot");
  var q2 = el("h2", "rv-q"), acts = el("div", "rv-acts");
  var q3 = el("h2", "rv-q"), runhead = el("div", "rv-runhead"), id = el("span", "rv-id"), nav = el("div", "rv-nav");
  var prev = el("button", "rv-btn", "←"), next = el("button", "rv-btn", "→"), nextOff = el("button", "rv-btn", "Next that differs");
  [prev, next, nextOff].forEach(function (b) { b.type = "button"; nav.appendChild(b); });
  prev.setAttribute("aria-label", "Previous run"); next.setAttribute("aria-label", "Next run");
  runhead.appendChild(id); runhead.appendChild(nav);
  var ticket = el("p", "rv-ticket"), turns = el("div", "rv-lanes");
  var full = el("details", "rv-full"), lanesBox = el("div", "rv-lanes");
  full.appendChild(el("summary", "", "Every model at every turn")); full.appendChild(lanesBox);
  var box = el("input"); box.type = "checkbox";
  var toggle = el("label", "rv-toggle"); toggle.appendChild(box); toggle.appendChild(document.createTextNode("count a reworded answer as different")); foot.appendChild(toggle);

  // ---- 1. Which model?
  function drawModels() {
    list.textContent = "";
    [["", ""], ["cost of a run", " rv-r"], ["runs done the same way as " + R.production, ""], ["", ""]].forEach(function (h) { list.appendChild(el("div", "rv-colhead" + h[1], h[0])); });
    ranked().forEach(function (s) {
      var row = el("div", "rv-model"); row.setAttribute("role", "button"); row.tabIndex = 0;
      row.setAttribute("aria-pressed", String(s.arm.id === chosen.id));
      row.appendChild(el("div", "rv-name", modelName(s.arm.label, s.missing)));
      var cost = el("div", "rv-cost");
      cost.appendChild(el("b", "", s.change == null ? "" : (s.change <= 0 ? "−" : "+") + Math.round(Math.abs(s.change) * 100) + "%"));
      cost.appendChild(el("small", "", s.cost == null ? "" : usd(s.cost)));
      row.appendChild(cost);
      var cell = el("div", "rv-barcell"); cell.appendChild(bar(s.on, total, false)); row.appendChild(cell);
      row.appendChild(count(s.on, total));
      var pick = function () { chosen = s.arm; drawAll(); };
      row.addEventListener("click", pick);
      row.addEventListener("keydown", function (e) { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); pick(); } });
      list.appendChild(row);
    });
    if (rerun) {
      // The same model run a second time: what "no change" scores.
      var row = el("div", "rv-model rv-again");
      row.appendChild(el("div", "rv-name", modelName(R.production + " again", missing(rerun.id))));
      var cost = el("div", "rv-cost"); cost.appendChild(el("small", "", usd(baseCost))); row.appendChild(cost);
      var cell = el("div", "rv-barcell"); cell.appendChild(bar(runsSame(rerun.id), total, true)); row.appendChild(cell);
      row.appendChild(count(runsSame(rerun.id), total));
      list.appendChild(row);
    }
  }

  // ---- 2. Where?
  function drawActions() {
    acts.textContent = "";
    var mine = byAction(chosen.id), again = rerun ? byAction(rerun.id).seen : {};
    ["", chosen.label + " did the same", "", rerun ? R.production + " again" : ""].forEach(function (h) { acts.appendChild(el("div", "rv-colhead", h)); });
    var all = { action: "every turn", same: 0, of: 0 }, allAgain = { same: 0, of: 0 };
    mine.list.forEach(function (a) { all.same += a.same; all.of += a.of; });
    Object.keys(again).forEach(function (k) { allAgain.same += again[k].same; allAgain.of += again[k].of; });
    var rows = [[all, rerun ? allAgain : null]].concat(mine.list.sort(function (a, b) { return a.same / a.of - b.same / b.of; }).map(function (a) { return [a, again[a.action] || null]; }));
    rows.forEach(function (r, i) {
      acts.appendChild(el("div", "rv-act" + (i === 0 ? " rv-all" : ""), r[0].action));
      acts.appendChild(bar(r[0].same, r[0].of, false));
      acts.appendChild(count(r[0].same, r[0].of));
      acts.appendChild(el("div", "rv-n rv-againn", r[1] ? r[1].same + " of " + r[1].of : ""));
    });
  }

  // ---- 3. One run.
  function card(act, cls, note) {
    var c = el("div", "rv-card" + (cls ? " " + cls : ""));
    if (!act) { c.textContent = note; return c; }
    act.calls.forEach(function (call) { c.appendChild(el("div", "rv-tool", toolName(call))); c.appendChild(el("div", "rv-a", args(call.arguments))); });
    if (!act.calls.length) { c.appendChild(el("div", "rv-tool", "answer")); c.appendChild(el("div", "rv-answer", act.text)); }
    if (note) c.appendChild(el("div", "rv-note", note));
    return c;
  }
  function drawLanes(rootEl, arms) {
    var run = R.runs[selectedRun]; rootEl.textContent = "";
    rootEl.style.gridTemplateColumns = "52px repeat(" + (arms.length + 1) + ", minmax(0, 1fr))";
    rootEl.appendChild(el("div")); rootEl.appendChild(el("div", "rv-lanehead", R.production));
    arms.forEach(function (arm) { rootEl.appendChild(el("div", "rv-lanehead", arm.rerun ? R.production + " again" : arm.label)); });
    run.turns.forEach(function (turn) {
      rootEl.appendChild(el("div", "rv-turnno", "turn " + turn.n));
      var cell = el("div", "rv-cell"); cell.appendChild(card(turn.recorded, "rv-rec", "")); rootEl.appendChild(cell);
      arms.forEach(function (arm) {
        var a = turn.arms[arm.id], c = el("div", "rv-cell"), s = same(turn, arm.id);
        if (!a || !a.act) c.appendChild(card(null, "rv-none", "no reply"));
        else if (a.kind === "unjudged") c.appendChild(card(a.act, "rv-none", a.note));
        else if (s === false) c.appendChild(card(a.act, "rv-off", a.note));
        else if (a.kind === "text") c.appendChild(card(null, "rv-same", "= answered, in other words"));
        else c.appendChild(card(null, "rv-same", "= the same"));
        rootEl.appendChild(c);
      });
    });
  }
  function drawRun() {
    var run = R.runs[selectedRun];
    var sameN = run.turns.filter(function (t) { return same(t, chosen.id) === true; }).length;
    q3.textContent = chosen.label + " on run " + (selectedRun + 1) + " of " + total + ": " + sameN + " of " + run.turns.length + " turns the same";
    id.textContent = run.id; ticket.textContent = run.text;
    drawLanes(turns, [chosen]); drawLanes(lanesBox, R.arms);
  }
  function firstThatDiffers(from) {
    for (var k = 0; k < total; k++) { var i = (from + k) % total; if (differs(R.runs[i], chosen.id)) return i; }
    return -1;
  }
  function drawAll() {
    drawModels();
    var v = (R.verdicts || []).filter(function (x) { return x.model === chosen.label; })[0];
    verdict.textContent = v ? chosen.label + ": " + v.line : "";
    q2.textContent = chosen.label + ", by what " + R.production + " did";
    drawActions();
    var i = firstThatDiffers(0); selectedRun = i < 0 ? 0 : i;
    drawRun();
  }
  function step(d) { selectedRun = (selectedRun + d + total) % total; drawRun(); }
  prev.addEventListener("click", function () { step(-1); });
  next.addEventListener("click", function () { step(1); });
  nextOff.addEventListener("click", function () { var i = firstThatDiffers(selectedRun + 1); if (i >= 0) { selectedRun = i; drawRun(); } });
  box.addEventListener("change", function () { countText = box.checked; drawAll(); });

  var verdict = el("p", "rv-verdict");
  [list, foot, verdict, q2, acts, q3, runhead, ticket, turns, full].forEach(function (n) { root.appendChild(n); });
  app.appendChild(root);
  drawAll();
}
