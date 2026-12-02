// An agent's runs, as three answers.
//   1. Which model keeps the agent's decisions?  One row per model.
//   2. Where does the chosen model leave the path?  By turn, and by decision.
//   3. What does that look like?  One run, the recorded turns along the top.
// The recorded path is grey. The page's "beyond" colour marks a turn where a
// model decided differently. ezswapRuns draws into `app` from the `runs` data.
function ezswapRuns(app, R) {
  "use strict";
  var NS = "http://www.w3.org/2000/svg";
  var countText = false, selectedRun = 0;
  var models = R.arms.filter(function (a) { return !a.rerun; });
  var rerun = R.arms.filter(function (a) { return a.rerun; })[0] || null;
  var total = R.runs.length;
  // Every turn the run recorded, replayed or not.
  R.runs.forEach(function (run) {
    var byN = {}, last = run.of || 0;
    run.turns.forEach(function (t) { byN[t.n] = t; last = Math.max(last, t.n); });
    run.all = [];
    for (var n = 1; n <= last; n++) run.all.push(byN[n] || { n: n, missing: true, arms: {} });
  });

  function el(tag, cls, text) { var n = document.createElement(tag); if (cls) n.className = cls; if (text != null) n.textContent = text; return n; }
  function svg(tag, attrs, text) {
    var n = document.createElementNS(NS, tag);
    for (var k in attrs) n.setAttribute(k, attrs[k]);
    if (text != null) n.textContent = text;
    return n;
  }
  var tipBox = el("div", "rv-tip");
  function tip(node, text) {
    node.addEventListener("mousemove", function (e) { tipBox.textContent = text; tipBox.style.display = "block"; tipBox.style.left = Math.min(e.clientX + 12, innerWidth - 350) + "px"; tipBox.style.top = (e.clientY + 14) + "px"; });
    node.addEventListener("mouseleave", function () { tipBox.style.display = "none"; });
  }
  function runsWord(n) { return n + (n === 1 ? " run" : " runs"); }
  function usd(v) { return v == null ? "" : "$" + (v < 0.01 ? v.toFixed(4) : v.toFixed(3)); }
  function clip(text, n) { text = String(text); return text.length > n ? text.slice(0, Math.max(1, n - 1)) + "…" : text; }
  function toolName(call) { return call.tool.split("#")[0]; }
  function did(act) { return act.calls.length ? act.calls.map(toolName).join(" + ") : "answer"; }
  function args(raw) {
    if (raw === null || typeof raw !== "object" || Array.isArray(raw)) return JSON.stringify(raw);
    return Object.keys(raw).map(function (k) { return k + ": " + JSON.stringify(raw[k]); }).join(", ");
  }
  // Arguments in a few words: the decisions, without prose.
  function brief(raw) {
    if (raw === null || typeof raw !== "object" || Array.isArray(raw)) return JSON.stringify(raw);
    return Object.keys(raw).filter(function (k) { return !(typeof raw[k] === "string" && /\s/.test(raw[k].trim())); })
      .map(function (k) { var v = raw[k]; return k + " " + (typeof v === "string" ? v : JSON.stringify(v)); }).join(", ");
  }
  // Does this turn leave the path? null: there is nothing to compare.
  function off(turn, arm) {
    var a = turn.arms[arm];
    if (!a || a.kind === "none" || a.kind === "unjudged") return null;
    if (a.kind === "text") return countText;
    return a.kind !== "same";
  }
  // The level after each turn: how many turns so far left the path.
  function levels(run, arm) {
    var level = 0;
    return run.all.map(function (turn) { var o = off(turn, arm); if (o) level++; return { level: level, off: o }; });
  }
  function ends(run, arm) { var ls = levels(run, arm); return ls.length ? ls[ls.length - 1].level : 0; }
  // How a model's runs end: [on the path, 1 turn off, 2, 3 or more].
  function spread(arm) {
    var out = [0, 0, 0, 0];
    R.runs.forEach(function (run) { out[Math.min(ends(run, arm), 3)]++; });
    return out;
  }
  // The mean cost of a run on this arm, over runs where every turn has one.
  function runCost(arm) {
    var sum = 0, n = 0;
    R.runs.forEach(function (run) {
      var c = 0, ok = run.turns.length > 0;
      run.turns.forEach(function (t) { var a = t.arms[arm]; if (a && a.costUsd != null) c += a.costUsd; else ok = false; });
      if (ok) { sum += c; n++; }
    });
    return n ? sum / n : null;
  }
  // Off-path turns by what was recorded there: [{action, off, of}].
  function byAction(arm) {
    var seen = {}, order = [];
    R.runs.forEach(function (run) {
      run.turns.forEach(function (t) {
        var o = off(t, arm); if (o === null) return;
        var action = t.recorded.calls.length ? toolName(t.recorded.calls[0]) : "answer";
        if (!seen[action]) { seen[action] = { action: action, off: 0, of: 0 }; order.push(action); }
        seen[action].of++; if (o) seen[action].off++;
      });
    });
    return order.map(function (k) { return seen[k]; });
  }
  var baseCost = rerun ? runCost(rerun.id) : null;
  var stats = function () {
    return models.map(function (m) {
      var s = spread(m.id), cost = runCost(m.id);
      return { arm: m, spread: s, on: s[0], cost: cost, change: baseCost && cost != null ? cost / baseCost - 1 : null };
    }).sort(function (a, b) { return b.on - a.on; });
  };
  var chosen = stats()[0].arm;

  // ---- 1. Which model keeps the agent's decisions?
  var root = el("div", "rv");
  var sub1 = el("p", "rv-sub"), list = el("div", "rv-models"), foot1 = el("div", "rv-foot");
  var box = el("input"); box.type = "checkbox";
  function drawModels() {
    list.textContent = "";
    var noiseOn = rerun ? spread(rerun.id)[0] : null;
    [["", ""], ["cost of a run", " rv-r"], ["runs, out of " + total, ""]].forEach(function (h) { list.appendChild(el("div", "rv-colhead" + h[1], h[0])); });
    stats().forEach(function (s) {
      var row = el("div", "rv-model"); row.setAttribute("role", "button"); row.tabIndex = 0;
      row.setAttribute("aria-pressed", String(s.arm.id === chosen.id));
      row.appendChild(el("div", "rv-name", s.arm.label));
      var cost = el("div", "rv-cost");
      cost.appendChild(el("b", "", s.change == null ? "" : (s.change <= 0 ? "−" : "+") + Math.round(Math.abs(s.change) * 100) + "%"));
      cost.appendChild(el("small", "", s.cost == null ? "" : usd(s.cost)));
      row.appendChild(cost);
      var cell = el("div", "rv-barcell");
      cell.appendChild(el("div", "rv-count", String(s.on)));
      var bar = el("div", "rv-bar");
      ["rv-on", "rv-l1", "rv-l2", ""].forEach(function (cls, i) {
        if (!s.spread[i]) return;
        var seg = el("div", "rv-seg" + (cls ? " " + cls : "")); seg.style.flex = s.spread[i] + " 0 0";
        tip(seg, runsWord(s.spread[i]) + (i === 0 ? " made every decision the recording made" : " left the recorded path at " + (i === 3 ? "3 or more turns" : i + (i === 1 ? " turn" : " turns"))));
        bar.appendChild(seg);
      });
      if (noiseOn != null) { var mark = el("div", "rv-noise"); mark.style.left = (100 * noiseOn / total) + "%"; bar.appendChild(mark); }
      cell.appendChild(bar); row.appendChild(cell);
      var pick = function () { chosen = s.arm; drawAll(); };
      row.addEventListener("click", pick);
      row.addEventListener("keydown", function (e) { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); pick(); } });
      list.appendChild(row);
    });
    foot1.textContent = "";
    [["rv-sw rv-on", "every decision the same"], ["rv-sw rv-l1", "1 turn different"], ["rv-sw rv-l2", "2"], ["rv-sw", "3 or more"]].forEach(function (k) {
      var key = el("span", "rv-key"); key.appendChild(el("span", k[0])); key.appendChild(document.createTextNode(k[1])); foot1.appendChild(key);
    });
    if (noiseOn != null) {
      var key = el("span", "rv-key"); key.appendChild(el("span", "rv-tick"));
      key.appendChild(document.createTextNode(R.production + " run again: " + noiseOn + (baseCost != null ? ", " + usd(baseCost) + " a run" : ""))); foot1.appendChild(key);
    }
    var toggle = el("label", "rv-toggle"); toggle.appendChild(box); toggle.appendChild(document.createTextNode("count reworded answers too")); foot1.appendChild(toggle);
  }

  // ---- 2. Where does the chosen model leave the path?
  var q2 = el("h2", "rv-q"), where = el("div", "rv-where"), treeBox = el("div"), actsBox = el("div");
  where.appendChild(treeBox); where.appendChild(actsBox);
  function drawTree() {
    treeBox.textContent = ""; treeBox.appendChild(el("h3", "", "by turn"));
    var maxTurns = 1, links = {}, nodes = {};
    R.runs.forEach(function (run) {
      var prev = 0;
      levels(run, chosen.id).forEach(function (l, i) {
        var a = Math.min(prev, 3), b = Math.min(l.level, 3);
        links[(i + 1) + ":" + a + ":" + b] = (links[(i + 1) + ":" + a + ":" + b] || 0) + 1;
        nodes[(i + 1) + ":" + b] = (nodes[(i + 1) + ":" + b] || 0) + 1;
        prev = l.level; maxTurns = Math.max(maxTurns, i + 1);
      });
    });
    var W = 520, left = 14, right = 110, top = 22, gapY = 46, unit = 30 / total, H = top + 3 * gapY + 34;
    var x = function (turn) { return left + turn * ((W - left - right) / maxTurns); };
    var y = function (level) { return top + level * gapY; };
    var s = svg("svg", { viewBox: "0 0 " + W + " " + H, role: "img", "aria-label": chosen.label + ": how many runs have left the recorded path after each turn" });
    ["same as recorded", "1 turn different", "2", "3 or more"].forEach(function (name, lv) {
      s.appendChild(svg("line", { x1: left, x2: W - right, y1: y(lv), y2: y(lv), class: "rv-grid" }));
      s.appendChild(svg("text", { x: W - right + 10, y: y(lv) + 4 }, name));
    });
    for (var tn = 1; tn <= maxTurns; tn++) s.appendChild(svg("text", { x: x(tn), y: H - 6, "text-anchor": "middle" }, "turn " + tn));
    Object.keys(links).sort().forEach(function (key) {
      var p = key.split(":").map(Number), n = links[key];
      var x0 = x(p[0] - 1), x1 = x(p[0]), y0 = y(p[1]), y1 = y(p[2]), mid = (x0 + x1) / 2;
      var path = svg("path", { d: "M" + x0 + "," + y0 + " C" + mid + "," + y0 + " " + mid + "," + y1 + " " + x1 + "," + y1, class: "rv-link" + (p[2] === 0 ? " rv-on" : ""), "stroke-width": Math.max(1.5, n * unit) });
      tip(path, runsWord(n) + (p[1] === p[2] ? " decided the same at turn " + p[0] : " decided differently at turn " + p[0]));
      s.appendChild(path);
    });
    Object.keys(nodes).forEach(function (key) {
      var p = key.split(":").map(Number), n = nodes[key], r = Math.max(3, Math.sqrt(n) * 2.1);
      s.appendChild(svg("circle", { cx: x(p[0]), cy: y(p[1]), r: r, class: "rv-node" + (p[1] === 0 ? " rv-on" : "") }));
      if (n >= 2) s.appendChild(svg("text", { x: x(p[0]), y: y(p[1]) - r - 4, "text-anchor": "middle", class: "rv-ink rv-b" }, String(n)));
    });
    s.appendChild(svg("circle", { cx: x(0), cy: y(0), r: 5, class: "rv-node rv-on" }));
    treeBox.appendChild(s);
  }
  function drawActions() {
    actsBox.textContent = ""; actsBox.appendChild(el("h3", "", "by what " + R.production + " did at that turn"));
    var grid = el("div", "rv-acts"), noise = {};
    if (rerun) byAction(rerun.id).forEach(function (a) { noise[a.action] = a.of ? a.off / a.of : 0; });
    byAction(chosen.id).sort(function (a, b) { return b.off / b.of - a.off / a.of; }).forEach(function (a) {
      grid.appendChild(el("div", "rv-act", a.action));
      var track = el("div", "rv-track"), fill = el("div", "rv-fill"); fill.style.width = (100 * a.off / a.of) + "%"; track.appendChild(fill);
      if (noise[a.action] != null) { var mark = el("div", "rv-noise"); mark.style.left = (100 * noise[a.action]) + "%"; track.appendChild(mark); }
      tip(track, chosen.label + " decided differently at " + a.off + " of " + a.of + " turns where the recording did " + a.action + (noise[a.action] != null ? ". " + R.production + " run again: " + Math.round(noise[a.action] * a.of) : ""));
      grid.appendChild(track);
      var n = el("div", "rv-n"); n.appendChild(el("b", "", String(a.off))); n.appendChild(document.createTextNode(" of " + a.of)); grid.appendChild(n);
    });
    actsBox.appendChild(grid);
  }

  // ---- 3. One run.
  var q3 = el("h2", "rv-q"), runhead = el("div", "rv-runhead"), id = el("span", "rv-id"), nav = el("div", "rv-nav");
  var prev = el("button", "rv-btn", "←"), next = el("button", "rv-btn", "→"), nextOff = el("button", "rv-btn", "Next that differs");
  [prev, next, nextOff].forEach(function (b) { b.type = "button"; nav.appendChild(b); });
  prev.setAttribute("aria-label", "Previous run"); next.setAttribute("aria-label", "Next run");
  var ticket = el("p", "rv-ticket");
  var graph = svg("svg", { role: "img" });
  var cols = el("div", "rv-cols");
  var full = el("details", "rv-full"), lanesBox = el("div", "rv-lanes");
  full.appendChild(el("summary", "", "Every model at every turn")); full.appendChild(lanesBox);
  runhead.appendChild(id); runhead.appendChild(nav);

  function drawGraph() {
    var run = R.runs[selectedRun], s = graph;
    while (s.firstChild) s.removeChild(s.firstChild);
    var W = 1100, left = 0, n = run.all.length;
    var colW = Math.min(330, (W - left) / n), boxW = colW - 28;
    var maxCalls = Math.max.apply(null, run.all.map(function (t) { return t.missing ? 1 : Math.max(1, t.recorded.calls.length); }));
    var trunkH = 16 + maxCalls * 18, trunkY = 22, railY = trunkY + trunkH + 16, rowH = 54;
    var ls = levels(run, chosen.id), maxLevel = ls.length ? ls[ls.length - 1].level : 0;
    var yOf = function (level) { return railY + level * rowH; };
    var H = yOf(maxLevel) + (maxLevel ? 30 : 16);
    s.setAttribute("viewBox", "0 0 " + W + " " + H);
    s.setAttribute("aria-label", chosen.label + " on " + run.id + ": " + (maxLevel ? "decides differently at " + maxLevel + (maxLevel === 1 ? " turn" : " turns") : "makes every decision the recording made"));
    var xb = function (turn) { return left + (turn - 1) * colW; };
    var chars = function (px, per) { return Math.max(6, Math.floor(px / per)); };
    s.appendChild(svg("path", { d: "M" + xb(1) + "," + railY + " L" + (xb(n) + boxW) + "," + railY, class: "rv-rail" }));
    run.all.forEach(function (turn) {
      var x = xb(turn.n);
      s.appendChild(svg("text", { x: x, y: trunkY - 8 }, "turn " + turn.n));
      s.appendChild(svg("rect", { x: x, y: trunkY, width: boxW, height: trunkH, rx: 6, class: "rv-box rv-trunkbox" }));
      if (turn.missing) { s.appendChild(svg("text", { x: x + 12, y: trunkY + 21 }, "not replayed")); return; }
      var lines = turn.recorded.calls.length ? turn.recorded.calls.map(function (c) { return [toolName(c), brief(c.arguments)]; }) : [["answer", turn.recorded.text]];
      lines.forEach(function (line, k) {
        var text = svg("text", { x: x + 12, y: trunkY + 21 + k * 18, class: "rv-ink rv-mono rv-b" }, line[0]);
        text.appendChild(svg("tspan", { dx: 8, "font-weight": 400, fill: "var(--muted)" }, clip(line[1], chars(boxW - 30, 6.7) - line[0].length)));
        s.appendChild(text);
      });
    });
    // The model's line: on the rail while it decides the same, a level down
    // for each turn where it does not.
    var px = xb(1), py = yOf(0), d = "M" + px + "," + py;
    ls.forEach(function (l, k) {
      var turn = run.all[k], x0 = xb(turn.n), y = yOf(l.level), cx = (px + x0) / 2;
      d += " C" + cx + "," + py + " " + cx + "," + y + " " + x0 + "," + y + " L" + (x0 + boxW) + "," + y;
      px = x0 + boxW; py = y;
    });
    if (maxLevel) s.appendChild(svg("path", { d: d, class: "rv-line" }));
    ls.forEach(function (l, k) {
      var turn = run.all[k], x0 = xb(turn.n), y = yOf(l.level), a = turn.arms[chosen.id];
      if (l.off) {
        var g = svg("g", {});
        g.appendChild(svg("rect", { x: x0, y: y - 19, width: boxW, height: 38, rx: 6, class: "rv-box rv-offbox" }));
        g.appendChild(svg("text", { x: x0 + 12, y: y - 4, class: "rv-ink rv-mono rv-b" }, clip(did(a.act), chars(boxW - 22, 6.8))));
        g.appendChild(svg("text", { x: x0 + 12, y: y + 11, class: "rv-ink2" }, clip(a.note, chars(boxW - 22, 5.6))));
        tip(g, chosen.label + " at turn " + turn.n + ": " + did(a.act) + ". " + a.note + ".");
        s.appendChild(g);
      } else if (l.level > 0 && l.off === false) {
        s.appendChild(svg("text", { x: x0 + boxW / 2, y: y - 9, "text-anchor": "middle" }, "same as recorded here"));
      }
    });
    s.appendChild(svg("text", { x: xb(n) + boxW, y: yOf(maxLevel) + (maxLevel ? 26 : 22), "text-anchor": "end", class: "rv-ink rv-b" }, chosen.label + (maxLevel ? "" : ": every decision the same")));
  }
  function drawLanes() {
    var run = R.runs[selectedRun]; lanesBox.textContent = "";
    lanesBox.style.gridTemplateColumns = "44px repeat(" + (R.arms.length + 1) + ", minmax(0, 1fr))";
    lanesBox.appendChild(el("div")); lanesBox.appendChild(el("div", "rv-lanehead", R.production));
    R.arms.forEach(function (arm) { lanesBox.appendChild(el("div", "rv-lanehead", arm.rerun ? "run again" : arm.label)); });
    function card(act, cls, note) {
      var c = el("div", "rv-card" + (cls ? " " + cls : ""));
      if (!act) { c.textContent = note; return c; }
      act.calls.forEach(function (call) { c.appendChild(el("div", "rv-tool", toolName(call))); c.appendChild(el("div", "rv-a", args(call.arguments))); });
      if (!act.calls.length) { c.appendChild(el("div", "rv-tool", "answer")); c.appendChild(el("div", "rv-answer", act.text)); }
      if (note) c.appendChild(el("div", "rv-note", note));
      return c;
    }
    run.all.forEach(function (turn) {
      lanesBox.appendChild(el("div", "rv-turnno", "turn " + turn.n));
      var cell = el("div", "rv-cell"); cell.appendChild(turn.missing ? card(null, "rv-none", "not replayed") : card(turn.recorded, "", "")); lanesBox.appendChild(cell);
      R.arms.forEach(function (arm) {
        var a = turn.arms[arm.id], c = el("div", "rv-cell"), o = off(turn, arm.id);
        c.appendChild(a && a.act ? card(a.act, o ? "rv-off" : "", o ? a.note : "") : card(null, "rv-none", turn.missing ? "not replayed" : "no reply"));
        lanesBox.appendChild(c);
      });
    });
  }
  function drawPicker() {
    cols.textContent = "";
    R.runs.forEach(function (run, i) {
      var col = el("button", "rv-col"); col.type = "button";
      col.setAttribute("aria-label", run.id); col.setAttribute("aria-pressed", String(i === selectedRun));
      run.all.forEach(function (turn) { var o = off(turn, chosen.id); col.appendChild(el("span", "rv-sq" + (o === null ? " rv-none" : o ? " rv-off" : ""))); });
      tip(col, run.id + ": " + clip(run.text, 100));
      col.addEventListener("click", function () { selectedRun = i; drawRun(); });
      cols.appendChild(col);
    });
  }
  function drawRun() {
    var run = R.runs[selectedRun];
    q3.textContent = ""; q3.appendChild(document.createTextNode("What that looks like, on run " + (selectedRun + 1) + " of " + total));
    id.textContent = run.id; ticket.textContent = run.text;
    drawGraph(); drawLanes(); drawPicker();
  }
  function firstThatDiffers(from, least) {
    for (var k = 0; k < total; k++) { var i = (from + k) % total; if (ends(R.runs[i], chosen.id) >= least) return i; }
    return -1;
  }
  function drawAll() {
    sub1.textContent = runsWord(total) + " recorded on " + R.production + ". Every turn was replayed on each model, from the recorded history.";
    drawModels();
    q2.textContent = "Where " + chosen.label + " decides differently";
    drawTree(); drawActions();
    // Open on a run that shows it: two turns different, else one.
    var i = firstThatDiffers(0, 2); if (i < 0) i = firstThatDiffers(0, 1);
    selectedRun = i < 0 ? 0 : i;
    drawRun();
  }
  function step(d) { selectedRun = (selectedRun + d + total) % total; drawRun(); }
  prev.addEventListener("click", function () { step(-1); });
  next.addEventListener("click", function () { step(1); });
  nextOff.addEventListener("click", function () { var i = firstThatDiffers(selectedRun + 1, 1); if (i >= 0) { selectedRun = i; drawRun(); } });
  box.addEventListener("change", function () { countText = box.checked; drawAll(); });

  [sub1, list, foot1, q2, where, q3, runhead, ticket, graph, cols, full].forEach(function (n) { root.appendChild(n); });
  app.appendChild(root); app.appendChild(tipBox);
  drawAll();
}
