# Changelog

All notable changes to this project are recorded here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and the project
uses [semantic versioning](https://semver.org/). Until 1.0, a minor release
may change the command line or the `run.json` format.

## Unreleased

- Agent maps now separate incomplete runs and unnamed agents, preserve
  treatment labels, and follow the grid's part and field filters.
- Step replay respects disabled parallel calls, compares repeated calls
  independently of their order and distinguishes JSON answers from tools.

- `models` in `ezswap.yaml` can name the baseline and the candidates
  apart (`baseline:` and `candidates:`), and `rerun --baseline-model` does
  the same from the command line. A rerun sends the baseline's passes to
  that model whatever model the agent asks for, and when the recording was
  made on another model it records the baseline first and says so. Before,
  the baseline was whatever model the agent's command ran on.
- In the rerun's terminal view, `o` opens the page even when no
  `rerun.html` sits beside the result: it writes one into a new private
  folder, as the map explorer does. Before, the key was not offered there.

## 0.3.0 (2026-12-02)

Agents. Before this release `map` left out every call that offered tools.

### Rerun: your agent's own path on each model

- `ezswap rerun --models LIST -- <command>` runs your agent again through
  the recorder, once on its own model and once per model, by rewriting the
  model name in each request. It compares every task with the recording:
  whether it ended in the same state (the same calls to the tools named
  with `--effects`), the turn at which it first called other tools, and
  the turns, tokens, cost and time it took. The agent's tools run for real
  on every pass. See `docs/rerun.md`.
- `rerun` shows the command it will run and the host that will receive the
  agent's API key, says when either came from `ezswap.yaml`, and asks.
  `--yes` does not skip that question for a command or upstream from a
  settings file. Each pass then draws a bar that fills as its calls come
  in.
- It writes `rerun.json` and a page with four sections. Path: every task
  as a line that leaves the recorded path at a turn, drawn a turn at a
  time. Performance: each model at the share of tasks that ended in the
  same state against the share of the recording's cost it saves, so the
  top right is best, above a table of turns, tokens, cost and time. End
  state: tasks that ended in the recording's state, and judged answers
  that say the same. Task replayer: one task, every pass turn by turn.
- On a terminal it ends in an interactive view with the first three as
  panels (`1`, `2`, `3`). `t` opens one task as a table with a column per
  turn. `report` reopens a `rerun.json`.
- Each model gets a sentence and a mark, read against a second run of the
  recorded model: no more different than that second run, close, or not a
  like-for-like swap. Close means it ends more tasks differently than the
  second run does, but at most `--close-percent` of them (default 25).
- `--min-saving-percent` (default 50) is the least cost saving that puts a
  model in the Performance chart's target box, with at least 100 minus
  `close-percent` of tasks the same. It moves the box and nothing else.
- `rerun --judge` and `ezswap judge <rerun.json>` ask a judge model
  whether each task's final answer says the same as the recording's.
- `ezswap.yaml` can hold a rerun's `command`, `models`, `effects`,
  `upstream`, `port` and the two thresholds. The thresholds are read when
  a result is opened too. In the terminal view, `c` opens the file in your
  editor and reads them again when you close it.

- A rerun checks what it can before it spends. It refuses options it
  cannot honour, `--budget` among them. It reads the recording first and
  stops on one it cannot read. Against a provider's own API it sends the
  model as that API names it (`gpt-5-mini` for `openai/gpt-5-mini`) and
  refuses a model that API does not serve.
- A task ends in the same state only when both runs ended with an answer:
  a reply cut off at the output limit, a refusal or a run that stopped in
  its tool loop does not count. A pass that did not run every recorded
  task gets no sentence of agreement. An argument's JSON type is part of
  an effect, so `"123"` and `123` differ.
- A pass whose recorder failed is an error, not a short result. Stopping a
  rerun stops the agent and whatever it started. Each pass has a folder of
  its own. A settings-file command runs through `cmd` on Windows.
- `ezswap judge rerun.json` keeps the question the file was judged by
  unless you give another.

### Step replay in `map`

- `map` replays agent steps. A call that offers tools, or whose
  conversation holds tool calls and results, is replayed with its recorded
  history and the same tools, and compared on its next action: the tools
  called and their arguments, or the answer. No tool runs again. Steps are
  split into parts by what production did next, such as
  `page_security @support-agent`. See "Agent steps" in
  `docs/sensitivity-map.md`.
- For an agent, `map` samples whole runs: `--per-part N` is the latest N
  runs, every step of each. The page and the explorer open on the agent,
  in one measure: the runs each model did the same way as the recording,
  beside the cost of a run and production's own model run again. The grid
  of parts is one key away (`g`) in the explorer and folded at the foot of
  the page.

### Also

- Every view ends in a sentence per model. It says "behaves like" and
  "differs", never better or worse, and it does not recommend a switch:
  finding no difference in a small sample is not finding there is none.
- `--judge-question` (`judge-question:` in `ezswap.yaml`) sets what the
  judge asks: `strict` (the same facts, commitments and next steps, the
  default for `map`), `outcome` (the same actions, decisions and findings,
  the default for a rerun) or a sentence of your own. The result file
  records the question, and another question judges again.
- `skills/ezswap` is an agent skill: copy it into a coding agent's skills
  folder and the agent can explain ezswap and run it, asking before any
  step that spends money or runs your agent's tools.
- The guided workflow offers Rerun on its first screen and after Record,
  and "Open a result" offers the result made last.
- The guided workflow no longer stops with "--upstream is for record" when
  a map is run straight after recording.
- The bundled price catalog is metergraph-core's of 2026-11-27.1, with
  Bedrock geographic profiles and OpenAI embeddings priced.
- A long value in the guided workflow's menu, such as the command that
  runs your agent, wraps under its prompt and is no longer cut off. A file
  that is a result, given where a trace file is asked for, is opened.
- The guided workflow's screens and the map explorer keep a left margin
  and wrap sentences at 88 columns. Analyze lists an agent's steps under
  the agent, with what each compares, and leaves a part with too few cases
  unticked.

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
