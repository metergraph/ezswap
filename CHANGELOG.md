# Changelog

All notable changes to this project are recorded here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and the project
uses [semantic versioning](https://semver.org/). Until 1.0, a minor release
may change the command line or the `run.json` format.

## Unreleased

- A rerun's page and terminal view are three panels, one question each.
  The path: every task as a line that leaves the recording's path at the
  turn the model called other tools, drawn a turn at a time, and whether it
  still ended in the same state. What a task takes: turns, tokens, cost,
  and median and 95th percentile time. How it finishes: tasks that ended
  with an answer, were cut off, refused or stopped on a tool call.
- The rerun page's sections are named Path, Performance, End state and
  Task replayer. Performance is one chart and one table. End state leads
  with the tasks that ended in the recording's state.
- The Performance chart puts every model at the share of tasks that ended
  in the same state against the share of the recording's cost it saves,
  so the top right is best, with a box for the target: at least
  `--min-saving-percent` saved (`min-saving-percent:` in `ezswap.yaml`,
  default 50) and at least 100 minus `close-percent` of tasks the same.
  Each point has its verdict's colour.
- In the terminal, the second panel is Performance, with that chart above
  the table. One task is a table: a column per turn with its tools, turns
  that called other tools than the recording in colour, and each pass's
  turns, tokens, cost and time on its row.
- A rerun has a third verdict, close: the model ends more tasks
  differently than a second run of the recorded model does, but at most
  `--close-percent` of them (`close-percent:` in `ezswap.yaml`, default
  25, read when a result is opened too).
- The page and the terminal view mark each model with its verdict: a green
  tick for a candidate to switch, a yellow dot for close, a cross for not
  a like-for-like swap, a ring for the recorded model run again. The judge's question is listed sentence by
  sentence, with where to change it.
- The guided flow's "Open a result" offers the result made last, the
  map's or the rerun's.
- `skills/ezswap` is an agent skill: copy it into a coding agent's skills
  folder and the agent can explain ezswap and run it, asking before any
  step that spends money or runs your agent's tools.
- In the rerun's terminal view, `t` opens the tasks (Enter still does),
  and `c` opens `ezswap.yaml` in your editor and reads `close-percent`
  and `min-saving-percent` again when you close it.
- `rerun` draws each pass as it runs, a bar that fills as the calls come
  in, and the comparison of final answers the same way.
- `rerun --judge` and `ezswap judge <rerun.json>` ask the judge whether
  each task's final answer says the same as the recording's.
- `--judge-question` (`judge-question:` in `ezswap.yaml`) sets what the
  judge asks: `strict` (the same facts, commitments and next steps, the
  default for `map`), `outcome` (the same actions, decisions and findings,
  the default for a rerun's final answers) or a sentence of your own. The
  result file records the question, and another question judges again.
- Every view ends in a sentence per model: a candidate to switch, a
  candidate for some parts and which it differs on, or not a like-for-like
  swap, with the change in cost. A rerun's sentence reads each model
  against a second run of the recorded one. It says "behaves like" and
  "differs", never better or worse.
- `rerun` shows the command it will run and the host that will receive the
  agent's API key, says when either came from `ezswap.yaml`, and asks.
  `--yes` does not skip that question for a command or upstream from a
  settings file.

- `ezswap rerun --models LIST -- <command>` runs your agent again through
  the recorder, once per model, by rewriting the model name in each
  request. It compares every task with the recording: whether it ended in
  the same state (the same calls to the tools named with `--effects`), and
  the turns, tokens, cost and time it took. Each model takes its own path,
  so a task can take more or fewer turns than it did when recorded. The
  agent's tools run for real on every pass. On a terminal it ends in an
  interactive view of the passes and of each task's paths, and the guided
  workflow offers it on its first screen. See `docs/rerun.md`.
- `map` replays agent steps. A call that offers tools, or whose conversation
  holds tool calls and results, is replayed with its recorded history and
  the same tools, and compared on its next action: the tools called and
  their arguments, or the answer. No tool runs again. Steps are split into
  parts by what production did next, such as `page_security @support-agent`.
  Before, `map` left these calls out. See "Agent steps" in
  `docs/sensitivity-map.md`.
- For an agent, `map` samples whole runs: `--per-part N` is the latest N
  runs, every step of each. The HTML page and the explorer open on the
  agent, in one measure: the runs each model did the same way as the
  recording, beside the cost of a run and production's own model run
  again; the turns the chosen model did the same at, by what the recording
  did there; and one run turn by turn. The grid of parts is one key away
  (`g`) in the explorer and folded at the foot of the page.
- The guided workflow no longer stops with "--upstream is for record" when
  a map is run straight after recording.
- The guided workflow's screens and the map explorer keep a left margin,
  wrap sentences at 88 columns and give the explorer's columns room for
  their headers. Analyze lists an agent's steps under the agent, with what
  each compares, and leaves a part with too few cases unticked.

## 0.2.0 (2026-11-30)

- Opt-in anonymous telemetry. It is off by default: the guided workflow
  asks once, and `ezswap telemetry on` or `off` changes the answer. An
  opted-in command reports that it ran, how it ended, counts and public
  model names, never a prompt, reply, key, path or private name. See
  `docs/telemetry.md`. This build ships with no project key, so it does not
  ask or send yet.
- Analyze, the guided workflow's second step, opens on an objective: reduce
  cost, improve quality or try the latest models. It suggests the models to
  try from a list built into `ezswap`, compared by price with the model in
  your traces.
- The guided workflow is three named steps: Record, Analyze and Map. The
  start menu asks which to begin at and no longer offers the demo, which
  stays as `ezswap demo`.
- The bundled price catalog is refreshed to metergraph-core's catalog of
  2026-11-26 and now covers 444 models.

## 0.1.1 (2026-11-20)

- The first release on npm. The 0.1.0 release workflow passed npm a path it
  read as a GitHub repository, so no 0.1.0 package was published. 0.1.0 is
  on GitHub Releases and Homebrew only.
- The release can be run again after a partial npm failure: a version that
  is already on the registry is skipped.

## 0.1.0 (2026-11-20)

The first public release.

### The guided workflow

- `ezswap` with no command, on an interactive terminal, walks
  through recording, planning (parts, models, cases per part and the judge,
  with a live estimate) and mapping, and ends in the map explorer.
- The map explorer: a grid of every model on every part, each cell's
  figures and changed cases, and each case's replies side by side. `o` opens
  the HTML page.
- `record` shows a live dashboard of calls per part on a terminal.

### The sensitivity map

- `map` groups an app's model calls into parts, replays a sample of each
  part on the models you name and twice on production's own model, and
  labels each part `beyond noise` only when a model changes more answers
  than a rerun of production does (a paired sign test at 5%).
- `estimate --map` lists the parts, what each is compared on and what the
  map will cost, before anything is spent.
- `--judge` compares free-text parts with a decision model
  (`typesafe-ai/jev` through the Vercel AI Gateway), asked in both orders.
  `judge <run.json>` does the same for a map already made. Off by default.
- With two or more models, the map starts with a summary of every model on
  every part, with the mean change in cost per call.
- The map says when replies were cut off at the output cap, and whether
  reasoning used it up.

### Settings

- `estimate`, `map` and `run` read `ezswap.yaml` from the working
  directory: the option names as keys, with flags winning. `--config FILE`
  and `--no-config` choose another file or none.

### Recording and reading traces

- `record` runs a local proxy on `127.0.0.1` that forwards an app's model
  calls to one provider and writes each call to `traces.jsonl`. Keys pass
  through and are never written. `--fresh` starts an empty file and keeps
  the previous one beside it.
- Reads ezswap JSONL, raw provider request and response logs (including
  Helicone and LiteLLM), Langfuse observation exports and OpenTelemetry
  GenAI spans.

### Comparing models

- `run` replays the latest calls of a trace file on other models and
  reports cost, quality and latency against production and against
  production replayed twice (the noise floor). `report` opens an
  interactive explorer on the result.
- Any OpenAI-compatible endpoint: OpenRouter, OpenAI, Vercel AI Gateway,
  LiteLLM, Ollama, or a base URL.
- `--html FILE` writes any result as one self-contained page that makes no
  network request.

### Spend and pricing

- Every run is priced before it starts, asks before spending, reserves each
  call's maximum cost at the full rate and stops at `--budget`. A model
  billed above its catalog price gets larger reservations for the rest of
  the run instead of stopping it.
- A bundled price catalog covers several hundred models. Models it lacks are
  priced through Metergraph's free Pricing API, which receives model names
  only. `--no-price-lookup` turns it off.

### Distribution

- Prebuilt binaries for macOS, Linux and Windows (amd64 and arm64), a
  Homebrew cask, npm packages, and `go install`.
