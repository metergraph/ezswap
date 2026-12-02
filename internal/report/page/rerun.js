// A rerun: the same agent run again on each model, task by task. Four
// sections, each for one thing a developer checks before changing a model:
//   Path: every task as a line that leaves the recording's path at the
//     turn the model called other tools.
//   Performance: where each model lands, same end state against cost, and
//     what a task takes in turns, tokens, cost and time.
//   End state: how many tasks ended in the recording's state, and whether
//     the final answers say the same.
//   Task replayer: one task, every pass's own path turn by turn.
// ezswapRerun draws into `app` from the page's data.
function ezswapRerun(app, D) {
  "use strict";
  var total = D.tasks.length, task = 0;
  var chosen = (D.arms.filter(function (a) { return !a.baseline && !a.again; })[0] || D.arms[0]).id;

  function el(tag, cls, text) { var n = document.createElement(tag); if (cls) n.className = cls; if (text != null) n.textContent = text; return n; }
  function usd(v) { return v == null ? "" : "$" + (v < 0.01 ? v.toFixed(4) : v.toFixed(3)); }
  function tokens(v) { return v >= 1000 ? (v / 1000).toFixed(1) + "k" : String(Math.round(v)); }
  function seconds(ms) { return (ms / 1000).toFixed(1) + "s"; }
  function toolName(call) { return call.tool.split("#")[0]; }
  function brief(raw) {
    if (raw === null || typeof raw !== "object" || Array.isArray(raw)) return JSON.stringify(raw);
    return Object.keys(raw).filter(function (k) { return !(typeof raw[k] === "string" && /\s/.test(raw[k].trim())); })
      .map(function (k) { var v = raw[k]; return k + " " + (typeof v === "string" ? v : JSON.stringify(v)); }).join(", ");
  }
  // A figure against the recording's: "−95%", "+17%", or "same".
  function times(v, base) {
    if (!base) return "";
    var change = Math.round((v / base - 1) * 100);
    return change === 0 ? "same" : (change < 0 ? "−" : "+") + Math.abs(change) + "%";
  }
  var base = D.summary.filter(function (s) { return s.arm.baseline; })[0];

  var NS = "http://www.w3.org/2000/svg";
  function svg(tag, attrs, parent) { var n = document.createElementNS(NS, tag); for (var k in attrs) n.setAttribute(k, attrs[k]); if (parent) parent.appendChild(n); return n; }
  function summaryOf(id) { return D.summary.filter(function (s) { return s.arm.id === id; })[0]; }
  function name(arm) { return arm.label + (arm.baseline ? " (recorded)" : ""); }
  // A pass's verdict as a mark: no more different than noise, close, or not a
  // like-for-like swap. The recorded model run again is the reference.
  function sign(s) {
    var kind = s.arm.again ? "ref" : s.kind || "none", mark = { "switch": "✓", close: "●", differs: "✕", ref: "○" }[kind] || "";
    var words = { "switch": "No more different than the recorded model run again", close: "Close", differs: "Not a like-for-like swap", ref: "The recorded model, run again" }[kind] || "";
    var n = el("span", "rr-sign rr-k-" + kind, mark); if (words) { n.title = words; n.setAttribute("aria-label", words); }
    return n;
  }
  function runsOf(id) { return D.tasks.map(function (t) { return t.runs[id]; }).filter(Boolean); }
  function countBy(list) {
    var m = {}; list.forEach(function (e) { var k = e.split(" (")[0]; m[k] = (m[k] || 0) + 1; });
    return Object.keys(m).sort(function (a, b) { return m[b] - m[a] || (a < b ? -1 : 1); }).map(function (k) { return k + " " + m[k]; }).join(", ");
  }
  var still = !window.matchMedia || window.matchMedia("(prefers-reduced-motion: reduce)").matches;
  var others = D.arms.filter(function (a) { return !a.baseline; });
  var lastTurn = 2;
  D.tasks.forEach(function (t) { others.forEach(function (a) { var r = t.runs[a.id]; if (r) lastTurn = Math.max(lastTurn, r.diverged || 0); }); });
  lastTurn = Math.min(lastTurn, 6);

  var root = el("div", "rr"), verdict = el("p", "rr-verdict");
  function panel(title) { var p = el("section", "rr-panel"); p.appendChild(el("h2", "rr-q", title)); root.appendChild(p); return p; }

  // ---- 1. The path. Every task starts on the recording's path; a line
  // leaves it at the turn the model called other tools, and ends with the
  // tasks that ended in the same state, or with the ones that did not.
  var rivers = [], uid = 0;
  function river(host, arm, W, gap, labels, big) {
    var runs = runsOf(arm.id), n = runs.length;
    var x0 = 4, xE = W - labels, top = big ? 26 : 6, lane = big ? Math.max(1.5, Math.min(3, 150 / Math.max(n, 1))) : Math.max(0.6, Math.min(1.4, 60 / Math.max(n, 1)));
    var X = [0]; for (var k = 1; k <= lastTurn; k++) X.push(x0 + (xE - x0) * k / (lastTurn + 1));
    var off = top + n * lane + gap;
    var left = runs.filter(function (r) { return r.diverged > 0; }).sort(function (a, b) { return b.diverged - a.diverged || (b.same - a.same); });
    var trunk = runs.slice().sort(function (a, b) { return (a.diverged === 0 ? -1 : b.diverged === 0 ? 1 : b.diverged - a.diverged); });
    var same = runs.filter(function (r) { return r.same; }).sort(function (a, b) { return a.diverged - b.diverged; });
    var diff = runs.filter(function (r) { return !r.same; });
    var H = off + Math.max(left.length, diff.length, 4) * lane + 10;
    var g0 = svg("svg", { viewBox: "0 0 " + W + " " + H, width: "100%", role: "img" });
    svg("title", {}, g0).textContent = arm.label + ": " + same.length + " of " + n + " tasks ended in the same state";
    var id = "rr-clip-" + (uid++), clip = svg("rect", { x: 0, y: 0, width: still ? W : 0, height: H }, svg("clipPath", { id: id }, g0));
    var g = svg("g", { "clip-path": "url(#" + id + ")" }, g0), bend = big ? 34 : 16;
    runs.forEach(function (r) {
      var y = top + trunk.indexOf(r) * lane, end = r.same ? top + same.indexOf(r) * lane : off + diff.indexOf(r) * lane, d = "M" + x0 + " " + y, cur = y;
      var turn = Math.min(r.diverged, lastTurn);
      if (turn > 0) { var x = X[turn], to = off + left.indexOf(r) * lane; d += "H" + (x - bend) + "C" + (x - bend / 3) + " " + y + "," + (x - bend * 2 / 3) + " " + to + "," + x + " " + to; cur = to; }
      d += "H" + (xE - bend) + "C" + (xE - bend / 3) + " " + cur + "," + (xE - bend * 2 / 3) + " " + end + "," + xE + " " + end + "H" + (xE + 8);
      svg("path", { d: d, "class": "rr-line" + (r.same ? (r.diverged ? " rr-back" : "") : " rr-off"), "stroke-width": Math.max(1, lane * 0.55) }, g);
    });
    function text(x, y, s, cls, anchor) { var t = svg("text", { x: x, y: y, "class": cls || "rr-axis", "text-anchor": anchor || "start" }, g0); t.textContent = s; return t; }
    if (big) {
      text(x0, 14, n + (n === 1 ? " task" : " tasks"));
      for (k = 1; k <= lastTurn; k++) text(X[k], 14, "turn " + k, "", "middle");
      text(xE, 14, "end", "", "middle");
    }
    if (big && left.length) text(x0, off + 13, "left the recorded path");
    var ends = [text(xE + 14, top + Math.max(same.length * lane / 2, 4) + 4, same.length + (big ? " same end state" : " same"), "rr-endn")];
    if (diff.length) ends.push(text(xE + 14, off + Math.max(diff.length * lane / 2, 4) + 4, diff.length + (big ? " ended differently" : " differ"), "rr-endn"));
    ends.forEach(function (t) { t.style.opacity = still ? 1 : 0; });
    var stops = [0]; for (k = 1; k <= lastTurn; k++) stops.push(X[k] + 6); stops.push(W);
    rivers.push({ clip: clip, stops: stops, ends: ends });
    host.appendChild(g0);
  }
  var p1 = panel("Path");
  var small = el("div", "rr-small"), bigHead = el("div", "rr-bighead"), bigName = el("b"), caption = el("span", "rr-caption"), replay = el("button", "rr-btn", "Replay");
  var big = el("div", "rr-big"), pathFacts = el("div", "rr-facts");
  replay.type = "button"; bigHead.appendChild(bigName); bigHead.appendChild(caption); bigHead.appendChild(replay);
  [small, bigHead, big, pathFacts].forEach(function (n) { p1.appendChild(n); });
  var frame = 0, timer = 0;
  function onPath(id, turn) { return runsOf(id).filter(function (r) { return !r.diverged || r.diverged > turn; }).length; }
  function say(step) {
    var s = summaryOf(chosen), n = s.ran;
    caption.textContent = step > lastTurn ? s.same + " of " + n + " ended in the same state" : step ? "turn " + step + ": " + onPath(chosen, step) + " of " + n + " still on the recorded path" : "";
  }
  function play() {
    cancelAnimationFrame(frame); clearTimeout(timer);
    if (still) { say(lastTurn + 1); return; }
    rivers.forEach(function (r) { r.clip.setAttribute("width", 0); r.ends.forEach(function (t) { t.style.opacity = 0; }); });
    say(0);
    var seg = 0;
    (function run() {
      if (seg > lastTurn) return;
      var t0 = performance.now(), to = seg + 1; say(to);
      frame = requestAnimationFrame(function tick(now) {
        var p = Math.min(1, (now - t0) / 800), q = p * p * (3 - 2 * p);
        rivers.forEach(function (r) { r.clip.setAttribute("width", r.stops[seg] + (r.stops[to] - r.stops[seg]) * q); });
        if (p < 1) { frame = requestAnimationFrame(tick); return; }
        if (to > lastTurn) rivers.forEach(function (r) { r.ends.forEach(function (t) { t.style.opacity = 1; }); });
        seg++; timer = setTimeout(run, 550);
      });
    })();
  }
  replay.addEventListener("click", play);
  function fact(n, what, mark, details) {
    var f = el("div", "rr-fact"), b = el("b", "", String(n)); b.appendChild(el("i", "rr-mark " + mark)); f.appendChild(b); f.appendChild(el("span", "", what));
    (details || []).forEach(function (d) { if (d) f.appendChild(el("small", "", d)); });
    return f;
  }
  function drawPath() {
    cancelAnimationFrame(frame); clearTimeout(timer);
    rivers = []; small.textContent = ""; big.textContent = ""; pathFacts.textContent = "";
    others.forEach(function (arm) {
      var card = el("button", "rr-card"); card.type = "button"; card.setAttribute("aria-pressed", String(arm.id === chosen));
      var cardName = el("span", "rr-cardname"); cardName.appendChild(sign(summaryOf(arm.id))); cardName.appendChild(document.createTextNode(arm.label)); card.appendChild(cardName);
      river(card, arm, 330, 14, 80, false);
      card.addEventListener("click", function () { chosen = arm.id; draw(); });
      small.appendChild(card);
    });
    var arm = D.arms.filter(function (a) { return a.id === chosen; })[0], s = summaryOf(chosen), runs = runsOf(chosen);
    bigName.textContent = arm.label;
    river(big, arm, 900, 26, 150, true);
    var never = [], also = []; runs.forEach(function (r) { never = never.concat(r.missing || []); also = also.concat(r.extra || []); });
    pathFacts.appendChild(fact(s.same - s.returned, "stayed on the path, same end state", "rr-m-same"));
    pathFacts.appendChild(fact(s.returned, "left the path, same end state", "rr-m-back"));
    var how = [s.missed ? s.missed + " did less" : "", s.added ? s.added + " did more" : "", s.changed ? s.changed + " did it another way" : ""].filter(Boolean).join(", ");
    pathFacts.appendChild(fact(s.ran - s.same, "ended differently", "rr-m-off", [how, never.length ? "never did: " + countBy(never) : "", also.length ? "also did: " + countBy(also) : ""]));
    play();
  }

  // ---- Performance: where each model lands, then what a task takes.
  var p2 = panel("Performance"), land = el("div", "rr-land"), perf = el("div", "rr-perf"), turnsNote = el("p", "rr-note");
  p2.appendChild(land); p2.appendChild(perf); p2.appendChild(turnsNote);
  // Every pass as a point: tasks that ended in the same state against the
  // share of the recording's cost it saves. Saving grows to the right, so
  // the top right is the place to be, and a box marks the target: at least
  // the set saving, and at least the share of tasks that counts as close.
  // A point has its verdict's colour.
  function drawLand() {
    land.textContent = "";
    if (!base || !(base.costUsd > 0)) return;
    var pts = D.summary.filter(function (s) { return s.costUsd != null && s.ran; }).map(function (s) {
      return { s: s, saved: 100 * (1 - s.costUsd / base.costUsd), share: 100 * s.same / s.ran };
    });
    if (pts.length < 2) return;
    var least = Math.min.apply(null, pts.map(function (p) { return p.share; }));
    var low = Math.max(0, Math.floor((least - 5) / 10) * 10);
    var floor = Math.floor(Math.min(0, Math.min.apply(null, pts.map(function (p) { return p.saved; }))) / 10) * 10;
    var saving = D.minSavingPercent == null ? 50 : D.minSavingPercent, same = 100 - (D.closePercent == null ? 25 : D.closePercent);
    var W = 1100, H = 280, L = 52, R = 215, T = 36, B = 40, w = W - L - R, h = H - T - B;
    function X(saved) { return L + w * (Math.min(saved, 100) - floor) / (100 - floor); }
    function Y(share) { return T + h * (100 - Math.max(share, low)) / (100 - low); }
    var g = svg("svg", { viewBox: "0 0 " + W + " " + H, width: "100%", role: "img" });
    svg("title", {}, g).textContent = "Tasks that ended in the same state, against the cost saved per task";
    function t(x, y, str, cls, anchor) { var n = svg("text", { x: x, y: y, "class": cls || "rr-axis", "text-anchor": anchor || "start" }, g); n.textContent = str; return n; }
    [100, (100 + low) / 2, low].forEach(function (pct) {
      svg("line", { x1: L, x2: L + w, y1: Y(pct), y2: Y(pct), "class": "rr-grid" }, g);
      t(L - 10, Y(pct) + 4, Math.round(pct) + "%", "", "end");
    });
    svg("rect", { x: X(saving), y: T, width: L + w - X(saving), height: Y(same) - T, "class": "rr-target" }, g);
    t(X(saving) + 8, Y(same) - 8, "at least " + saving + "% saved, " + same + "% of tasks the same", "rr-targetname");
    t(L, 13, "tasks that ended in the same state, against cost saved per task");
    t(L, H - 8, floor + "% saved"); t(L + w, H - 8, "100% saved", "", "end");
    if (X(saving) - L > 90 && L + w - X(saving) > 110) t(X(saving), H - 8, saving + "%", "", "middle");
    var placed = [];
    pts.map(function (p) { return { s: p.s, x: X(p.saved), y: Y(p.share) }; })
      .sort(function (a, b) { return a.y - b.y; })
      .forEach(function (p) {
        var sel = p.s.arm.id === chosen, quiet = p.s.arm.baseline || p.s.arm.again, ly = p.y + 4;
        placed.forEach(function (q) { if (Math.abs(q.x - p.x) < 190 && ly - q.ly < 16) ly = q.ly + 16; });
        placed.push({ x: p.x, ly: ly });
        var dot = svg("circle", { cx: p.x, cy: p.y, r: sel ? 7 : 5, "class": "rr-dot" + (sel ? " rr-sel" : "") + (quiet ? " rr-ref" : " rr-k-" + (p.s.kind || "none")) }, g);
        var label = t(p.x + 12, ly, name(p.s.arm), "rr-dotname" + (sel ? " rr-sel" : quiet ? " rr-ref" : ""));
        if (!p.s.arm.baseline) [dot, label].forEach(function (n) { n.style.cursor = "pointer"; n.addEventListener("click", function () { chosen = p.s.arm.id; draw(); }); });
      });
    land.appendChild(g);
  }
  var measures = [
    ["Turns", function (s) { return s.turns; }, function (v) { return v.toFixed(1); }],
    ["Tokens", function (s) { return s.tokens; }, tokens],
    ["Cost", function (s) { return s.costUsd; }, usd],
    ["Time", function (s) { return s.medianLatencyMs || s.latencyMs; }, seconds]
  ];
  function drawCost() {
    drawLand();
    perf.textContent = "";
    [""].concat(measures.map(function (m) { return m[0]; })).concat(["p95 time"]).forEach(function (h) { perf.appendChild(el("div", "rr-colhead", h)); });
    D.summary.forEach(function (s) {
      var cls = (s.arm.id === chosen ? " rr-sel" : "") + (s.arm.baseline || s.arm.again ? " rr-ref" : "");
      perf.appendChild(el("div", "rr-pname" + cls, name(s.arm)));
      measures.forEach(function (m) {
        var v = m[1](s), top = Math.max.apply(null, D.summary.map(function (x) { return m[1](x) || 0; })) || 1;
        var cell = el("div", "rr-pcell" + cls), n = el("div", "rr-pval");
        n.appendChild(el("b", "", v == null ? "—" : m[2](v)));
        if (!s.arm.baseline && v != null && m[1](base) != null) n.appendChild(el("small", "", times(v, m[1](base))));
        var track = el("div", "rr-ptrack"), fill = el("div", "rr-pfill"); fill.style.width = (v == null ? 0 : 100 * v / top) + "%"; track.appendChild(fill);
        cell.appendChild(n); cell.appendChild(track); perf.appendChild(cell);
      });
      perf.appendChild(el("div", "rr-pcell rr-plain" + cls, s.p95LatencyMs ? seconds(s.p95LatencyMs) : "—"));
    });
    var s = summaryOf(chosen);
    turnsNote.textContent = s.arm.label + " took more turns than the recording on " + s.moreTurns + " of " + s.ran + " tasks, and fewer on " + s.fewerTurns + ". Per task: means, and the median for time.";
  }

  // ---- End state: the same state as the recording, and the same answer.
  var p3 = panel("End state"), ends = el("div", "rr-ends"), endNote = el("p", "rr-note"), asked = el("details", "rr-full");
  p3.appendChild(ends); p3.appendChild(endNote); p3.appendChild(asked);
  function share(n, of, quiet) {
    var cell = el("div", "rr-share" + (quiet ? " rr-ref" : "")), track = el("div", "rr-track"), fill = el("div", "rr-fill");
    fill.style.width = (of ? 100 * n / of : 0) + "%"; track.appendChild(fill); cell.appendChild(track);
    var c = el("span", "rr-n"); c.appendChild(el("b", "", String(n))); c.appendChild(document.createTextNode("of " + of)); cell.appendChild(c);
    return cell;
  }
  function drawEnds() {
    ends.textContent = ""; asked.textContent = "";
    var judged = D.summary.some(function (s) { return s.judged > 0; });
    // A column that reads "48 of 48" on every row says one thing: say it once.
    var allAnswered = D.summary.every(function (s) { return ((s.endings || {}).answer || 0) === s.ran; });
    var heads = ["", "same end state"]; if (!allAnswered) heads.push("ended with an answer"); if (judged) heads.push("answer says the same");
    ends.style.gridTemplateColumns = "max-content" + heads.slice(1).map(function () { return " minmax(140px, 1fr)"; }).join("");
    heads.forEach(function (h) { ends.appendChild(el("div", "rr-colhead", h)); });
    D.summary.forEach(function (s) {
      var quiet = s.arm.baseline || s.arm.again;
      ends.appendChild(el("div", "rr-ename" + (s.arm.id === chosen ? " rr-sel" : "") + (quiet ? " rr-ref" : ""), name(s.arm)));
      ends.appendChild(s.arm.baseline ? el("div", "rr-rest", "the recording") : share(s.same, s.ran, quiet));
      if (!allAnswered) {
        var e = s.endings || {}, cell = share(e.answer || 0, s.ran, quiet);
        var rest = Object.keys(e).filter(function (k) { return k !== "answer"; }).map(function (k) { return e[k] + " " + k; }).join(", ");
        if (rest) cell.appendChild(el("small", "rr-rest", rest));
        ends.appendChild(cell);
      }
      if (judged) ends.appendChild(!s.arm.baseline && s.judged ? share(s.answersSame, s.judged, quiet) : el("div"));
    });
    var notes = [];
    if (allAnswered) notes.push("Every pass ended every task with an answer.");
    notes.push(judged ? "A judge model compared each final answer with the recording's. Read each model against the second run of the recorded model: its answers differ too." : "The final answers were not compared. To compare them: ezswap judge rerun.json");
    endNote.textContent = notes.join(" ");
    asked.hidden = !(judged && D.judge && D.judge.question);
    if (!asked.hidden) { asked.appendChild(el("summary", "", "What the judge was asked")); asked.appendChild(el("pre", "", D.judge.question)); }
  }

  // ---- 2. One task.
  var q = el("h2", "rr-q", "Task replayer"), head = el("div", "rr-taskhead"), count = el("b"), id = el("span", "rr-id"), nav = el("div", "rr-nav");
  var prev = el("button", "rr-btn", "←"), next = el("button", "rr-btn", "→"), nextOff = el("button", "rr-btn", "Next that ends differently");
  [prev, next, nextOff].forEach(function (b) { b.type = "button"; nav.appendChild(b); });
  prev.setAttribute("aria-label", "Previous task"); next.setAttribute("aria-label", "Next task");
  head.appendChild(count); head.appendChild(id); head.appendChild(nav);
  var text = el("p", "rr-text"), strips = el("div", "rr-strips");
  var full = el("details", "rr-full"), fullText = el("pre"); full.appendChild(el("summary", "", "Every turn in full")); full.appendChild(fullText);

  function strip(arm, run, baseRun) {
    var who = el("div", "rr-who" + (arm.id === chosen ? " rr-sel" : ""));
    who.appendChild(el("b", "", arm.label + (arm.baseline ? " (recorded)" : "")));
    var path = el("div", "rr-path");
    if (!run) { who.appendChild(el("small", "", "")); path.appendChild(el("span", "rr-none", "did not run this task")); return [who, path]; }
    who.appendChild(el("small", "", run.turns.length + (run.turns.length === 1 ? " turn" : " turns") + " · " + tokens(run.tokens) + " tokens" + (run.costUsd != null ? " · " + usd(run.costUsd) : "") + " · " + seconds(run.latencyMs)));
    var extra = {}; (run.extra || []).forEach(function (e) { extra[e.split(" (")[0]] = true; });
    run.turns.forEach(function (turn, i) {
      if (i) path.appendChild(el("div", "rr-link"));
      var box = el("div", "rr-turn" + (turn.act.calls.length ? "" : " rr-answer"));
      if (!turn.act.calls.length) { box.appendChild(el("div", "rr-tool", "answer")); }
      turn.act.calls.forEach(function (call) {
        var line = el("div", !arm.baseline && extra[toolName(call)] ? "rr-extra" : "");
        line.appendChild(el("div", "rr-tool", toolName(call)));
        var a = brief(call.arguments); if (a) line.appendChild(el("div", "rr-arg", a));
        box.appendChild(line);
      });
      path.appendChild(box);
    });
    if (!arm.baseline) {
      var end = el("div", "rr-end" + (run.same ? " rr-ok" : ""));
      if (run.same) end.appendChild(el("b", "", "= same end state"));
      else {
        end.appendChild(el("b", "", "≠ ended differently"));
        (run.missing || []).forEach(function (m) { end.appendChild(el("div", "", "never did: " + m)); });
        (run.extra || []).forEach(function (m) { end.appendChild(el("div", "", "also did: " + m)); });
        if (!(run.missing || []).length && !(run.extra || []).length) end.appendChild(el("div", "", run.finished ? "the recording did not finish" : "did not reach an answer"));
      }
      if (run.ending && run.ending !== "answer") end.appendChild(el("div", "", "ended: " + run.ending));
      if (run.answerPDifferent != null) end.appendChild(el("div", "", run.answerPDifferent <= 0.5 ? "answer says the same" : "answer says something else"));
      path.appendChild(end);
    }
    return [who, path];
  }
  function drawTask() {
    var t = D.tasks[task], baseArm = D.arms.filter(function (a) { return a.baseline; })[0];
    count.textContent = "Task " + (task + 1) + " of " + total;
    id.textContent = t.id; text.textContent = t.text;
    strips.textContent = "";
    D.arms.forEach(function (arm) { strip(arm, t.runs[arm.id], t.runs[baseArm.id]).forEach(function (n) { strips.appendChild(n); }); });
    var lines = [];
    D.arms.forEach(function (arm) {
      var run = t.runs[arm.id]; if (!run) return;
      lines.push(arm.label + (arm.baseline ? " (recorded)" : ""));
      run.turns.forEach(function (turn, i) {
        if (!turn.act.calls.length) lines.push("  " + (i + 1) + ". answer: " + turn.act.text);
        turn.act.calls.forEach(function (c, k) { lines.push("  " + (k ? "   " : (i + 1) + ". ") + toolName(c) + " " + JSON.stringify(c.arguments)); });
      });
      lines.push("");
    });
    fullText.textContent = lines.join("\n");
  }
  function differs(i) { var run = D.tasks[i].runs[chosen]; return !run || !run.same; }
  function step(d) { task = (task + d + total) % total; drawTask(); }
  prev.addEventListener("click", function () { step(-1); });
  next.addEventListener("click", function () { step(1); });
  nextOff.addEventListener("click", function () {
    for (var k = 1; k <= total; k++) { var i = (task + k) % total; if (differs(i)) { task = i; break; } }
    drawTask();
  });
  for (var i = 0; i < total; i++) if (differs(i)) { task = i; break; }

  var effects = (D.effectTools || []).length ? "the same calls to " + D.effectTools.join(", ") : "the same tool calls, with the same arguments";
  var foot = el("p", "rr-foot", "Same end state: the agent made " + effects + ", in any order. A task leaves the path at the first turn where the model calls other tools than the recording did. Each model ran the whole task itself, so its tools ran too.");
  var p4 = el("section", "rr-panel");
  [q, head, text, strips, full].forEach(function (n) { p4.appendChild(n); });
  root.appendChild(p4); root.appendChild(foot);
  root.insertBefore(verdict, root.firstChild);
  app.appendChild(root);
  function draw() {
    var picked = summaryOf(chosen);
    verdict.textContent = "";
    if (picked && picked.verdict) { verdict.appendChild(sign(picked)); verdict.appendChild(document.createTextNode(picked.arm.label + ": " + picked.verdict)); }
    drawPath(); drawCost(); drawEnds(); drawTask();
  }
  draw();
}
