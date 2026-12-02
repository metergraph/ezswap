// A rerun: the same agent run again on each model, task by task.
//   1. One row per pass: tasks that ended in the recording's end state, and
//      what a task took (turns, tokens, cost, time).
//   2. One task: every pass's own path, turn by turn, and how it ended.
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

  // ---- 1. Every pass.
  var root = el("div", "rr"), passes = el("div", "rr-passes");
  function num(value, rel) { var c = el("div", "rr-num"); c.appendChild(el("b", "", value)); c.appendChild(el("small", "", rel || "")); return c; }
  function drawPasses() {
    passes.textContent = "";
    var picked = D.summary.filter(function (s) { return s.arm.id === chosen; })[0];
    verdict.textContent = picked && picked.verdict ? picked.arm.label + ": " + picked.verdict : "";
    [["", ""], ["tasks that ended in the same state", ""], ["", ""], ["turns", " rr-r"], ["tokens", " rr-r rr-hide"], ["cost", " rr-r"], ["time", " rr-r rr-hide"]]
      .forEach(function (h) { passes.appendChild(el("div", "rr-colhead" + h[1], h[0])); });
    D.summary.forEach(function (s) {
      var ref = s.arm.baseline || s.arm.again;
      var row = el("div", "rr-pass" + (ref ? " rr-ref" : ""));
      if (!ref) {
        row.setAttribute("role", "button"); row.tabIndex = 0; row.setAttribute("aria-pressed", String(s.arm.id === chosen));
        var pick = function () { chosen = s.arm.id; drawPasses(); drawTask(); };
        row.addEventListener("click", pick);
        row.addEventListener("keydown", function (e) { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); pick(); } });
      }
      row.appendChild(el("div", "rr-name", s.arm.label + (s.arm.baseline ? " (recorded)" : "")));
      var cell = el("div");
      if (!s.arm.baseline) { var track = el("div", "rr-track"), fill = el("div", "rr-fill"); fill.style.width = (total ? 100 * s.same / total : 0) + "%"; track.appendChild(fill); cell.appendChild(track); }
      row.appendChild(cell);
      var n = el("div", "rr-n");
      if (!s.arm.baseline) { n.appendChild(el("b", "", String(s.same))); n.appendChild(document.createTextNode("of " + total)); }
      row.appendChild(n);
      var b = s.arm.baseline ? null : base;
      row.appendChild(num(s.turns.toFixed(1), b ? times(s.turns, b.turns) : "a task"));
      var t = num(tokens(s.tokens), b ? times(s.tokens, b.tokens) : ""); t.className += " rr-hide"; row.appendChild(t);
      row.appendChild(num(usd(s.costUsd), b && b.costUsd && s.costUsd != null ? times(s.costUsd, b.costUsd) : ""));
      var d = num(seconds(s.latencyMs), b ? times(s.latencyMs, b.latencyMs) : ""); d.className += " rr-hide"; row.appendChild(d);
      passes.appendChild(row);
    });
  }

  // ---- 2. One task.
  var q = el("h2", "rr-q"), head = el("div", "rr-taskhead"), id = el("span", "rr-id"), nav = el("div", "rr-nav");
  var prev = el("button", "rr-btn", "←"), next = el("button", "rr-btn", "→"), nextOff = el("button", "rr-btn", "Next that ends differently");
  [prev, next, nextOff].forEach(function (b) { b.type = "button"; nav.appendChild(b); });
  prev.setAttribute("aria-label", "Previous task"); next.setAttribute("aria-label", "Next task");
  head.appendChild(id); head.appendChild(nav);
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
      if (run.same) end.textContent = "= same end state";
      else {
        end.appendChild(el("b", "", "≠ ended differently"));
        (run.missing || []).forEach(function (m) { end.appendChild(el("div", "", "never did: " + m)); });
        (run.extra || []).forEach(function (m) { end.appendChild(el("div", "", "also did: " + m)); });
        if (!(run.missing || []).length && !(run.extra || []).length) end.appendChild(el("div", "", run.finished ? "the recording did not finish" : "did not reach an answer"));
      }
      path.appendChild(end);
    }
    return [who, path];
  }
  function drawTask() {
    var t = D.tasks[task], baseArm = D.arms.filter(function (a) { return a.baseline; })[0];
    q.textContent = "Task " + (task + 1) + " of " + total;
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
  var foot = el("p", "rr-foot", "A task ended in the same state when the agent made " + effects + ", in any order. Each model ran the whole task itself, so its tools ran too.");
  var verdict = el("p", "rr-verdict");
  [passes, verdict, q, head, text, strips, full, foot].forEach(function (n) { root.appendChild(n); });
  app.appendChild(root);
  drawPasses(); drawTask();
}
