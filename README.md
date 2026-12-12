[![ezswap by Metergraph](docs/images/ezswap-banner.svg)](https://www.metergraph.dev/reduce-costs/?utm_source=github&utm_medium=referral&utm_campaign=ezswap&utm_content=banner)

# Which parts of your agent can run on a cheaper model?

ezswap is an open-source CLI from [Metergraph](https://www.metergraph.dev/reduce-costs/?utm_source=github&utm_medium=referral&utm_campaign=ezswap&utm_content=byline).
Replay your traces on a cheaper model. See which steps change more than
they do when you run your current model twice.

**[See how Metergraph tests cost savings on production traces →](https://www.metergraph.dev/reduce-costs/?utm_source=github&utm_medium=referral&utm_campaign=ezswap&utm_content=intro)** · [Install ezswap](#install)

```sh
brew install \
  metergraph/tap/ezswap
ezswap demo --map
```

The bundled demo runs offline without API keys. [Other ways to install](#install)

## Same model swap, different results

In the synthetic support desk demo, a customer ordered **5 units**.
The cheaper model extracted **6**. Here's how often the output changed
across 20 examples for each step.

| Step | Cost per call | Cheaper model | Current model rerun |
| --- | ---: | ---: | ---: |
| Extract order | 35% lower | 9/20 | 1/20 |
| Classify ticket | 36% lower | 2/20 | 3/20 |

Order extraction changed more than the baseline. Ticket classification
stayed within normal variation. A difference alone can't tell you which
answer was better.

![Excerpts from ezswap demo --map showing the two steps and the quantity changing from 5 to 6 on call-0003.](docs/images/demo-map.gif)

[Read the full demo output and how to interpret it](#reading-the-map)

## Take it further with Metergraph

**Would a change break a rule your product depends on?** For order
extraction, you might require that the quantity match the customer's
request even when the wording changes.

| | ezswap | Metergraph |
| --- | --- | --- |
| Start with | A trace file or a recorded agent run | Production traces |
| Compare | Outputs, tool calls, cost and latency | Candidate changes against your workflow's goals |
| Use it for | A local investigation | Tracking opportunities as traffic changes |

**[Explore Metergraph with sample data →](https://app.metergraph.dev/v1/guest/try?entry=ezswap&utm_source=github&utm_medium=referral&utm_campaign=ezswap&utm_content=results)**

Open **Experiments** in the read-only sample to compare models on cost,
latency and quality. The sample uses synthetic website audits. Your local
ezswap results stay on your machine.

[![Metergraph Experiments showing three candidate models for a synthetic website audit, with estimated savings and quality comparisons.](docs/images/metergraph-experiments.png)](https://app.metergraph.dev/v1/guest/try?entry=ezswap&utm_source=github&utm_medium=referral&utm_campaign=ezswap&utm_content=screenshot)

## Compare several models on the same calls

The [support desk example](https://github.com/metergraph/ezswap/tree/main/examples/support-desk)
uses a separate recording with four steps and three cheaper models.
Replay the recorded calls with `ezswap map` to compare each step without
running the app again.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="https://raw.githubusercontent.com/metergraph/ezswap/main/docs/images/map-dark.png">
  <img alt="The sensitivity map of a support desk recorded on Claude Sonnet 5.5: Claude Haiku 5.5 stays within noise on all four parts for 93% less per call, while GPT-5.4 nano changes 15 of 20 ticket classifications." src="https://raw.githubusercontent.com/metergraph/ezswap/main/docs/images/map-light.png">
</picture>

Here, Haiku 5.5 stays within normal variation on all four steps for 93%
less per call. GPT-5.4 nano changes 15 of 20 ticket classifications.
Sonnet changes none when run again.

## What happens when the agent takes a different path?

Give `ezswap rerun` the command that runs your agent. Each model can
choose its own tools. Compare the final state of each task along with
turns, tokens, cost and time.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="https://raw.githubusercontent.com/metergraph/ezswap/main/docs/images/rerun-dark.png">
  <img alt="A rerun of a support agent recorded on Claude Sonnet 5.5. Each of 48 tasks is a line that leaves the recorded path at the turn a model called other tools. Sonnet run again ends 46 tasks in the same state, Claude Haiku 5.5 ends 36, GPT-5.4 nano 22 and GPT-5.4 mini 27. On nano, 6 tasks stay on the path, 16 leave it and end the same, and 26 end differently. Below, a chart of tasks that ended the same against cost saved: only Haiku reaches the target box." src="https://raw.githubusercontent.com/metergraph/ezswap/main/docs/images/rerun-light.png">
</picture>

Each line is one of 48 synthetic tasks. On GPT-5.4 nano, 16 tasks leave
the recorded path but reach the same final state. Another 26 end
differently. The original model, Claude Sonnet 5.5, ends 46 of 48 tasks
in the same state when run again.

## Features

[![CI](https://github.com/metergraph/ezswap/actions/workflows/ci.yml/badge.svg)](https://github.com/metergraph/ezswap/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/metergraph/ezswap?sort=semver)](https://github.com/metergraph/ezswap/releases)
[![Go](https://img.shields.io/github/go-mod/go-version/metergraph/ezswap)](https://github.com/metergraph/ezswap/blob/main/go.mod)
[![License](https://img.shields.io/badge/license-Apache--2.0-blue)](https://github.com/metergraph/ezswap/blob/main/LICENSE)

- **Agents, task by task.** `rerun` runs your agent on each model and
  compares every task: whether it ended in the same state, and the turns,
  tokens, cost and time it took. A model that costs less per call and takes
  more turns shows up as both.
- **Your app, part by part.** Each place that calls a model, and each step
  of an agent, is compared on its own. Classification can move to a small
  model while refund decisions stay where they are.
- **Read against noise.** Your current model is run twice, so every figure
  is read against how much that model disagrees with itself. The map's
  labels come from a paired sign test.
- **JSON fields and free text.** Structured answers are compared field by
  field. Free-text replies can be compared by meaning with a judge model
  (`--judge`), asked in both orders.
- **One sentence per model.** Every view ends in a sentence per model that
  names where it differs. It says "behaves like" and "differs", never
  better or worse, and it does not tell you to switch.
- **Priced before it spends.** Every replay is estimated first, asks before
  spending, reserves each call's maximum cost and stops at your budget. A
  rerun shows the command it will run and where the calls go, and asks.
- **Your traces, or a recording.** Reads Langfuse exports, OpenTelemetry
  GenAI spans, raw provider logs (including Helicone and LiteLLM) and
  ezswap's own JSONL. `record` captures new ones through a local proxy.
- **Any OpenAI-compatible endpoint.** OpenRouter, OpenAI, Vercel AI Gateway,
  LiteLLM, Ollama, or your own base URL, with your own keys.
- **Local.** One binary, no account, and no telemetry unless you turn it
  on. Results stay on your machine as a terminal report, an interactive
  explorer or one self-contained HTML page.

## Install

```sh
brew install metergraph/tap/ezswap
```

or with Go 1.26 or later:

```sh
go install github.com/metergraph/ezswap/cmd/ezswap@latest
```

Prebuilt archives for macOS, Linux and Windows (amd64 and arm64) are on the
[releases page](https://github.com/metergraph/ezswap/releases).

## Quick start

On a terminal, `ezswap` with no command walks you through it: Record your
app's calls, then either Rerun your agent on other models or Analyze the
recording (the call sites found, the models to try and the price) and Map
where answers change. The same steps as commands:

```sh
ezswap demo --map    # a bundled map: no keys, no network

# Already exporting traces? Start from that file. Nothing to record.
ezswap estimate langfuse-export.json --map --models openai/gpt-5-mini

# No traces yet: capture your app's calls, then press q.
ezswap record

# An agent you can run from a command: each model's own path.
ezswap rerun --models openai/gpt-5-mini --effects issue_refund,escalate -- python agent.py

# Any app, from the recording alone: where answers and decisions change.
ezswap estimate ezswap-out/traces.jsonl --map --models openai/gpt-5-mini
ezswap map ezswap-out/traces.jsonl --models openai/gpt-5-mini --html map.html
```

## Run your agent on another model

An agent takes its own path on each model, so the question is where it ends
up and what it took to get there. `rerun` runs your agent again, once per
model, and compares every task.

1. **Send your agent's model calls through the recorder.** Set its base URL
   to `http://127.0.0.1:8787/v1`, and send one `X-Ezswap-Trace` header value
   per task so tasks can be matched.
2. **Record a run on the model you use now.**

   ```sh
   ezswap record --upstream https://api.openai.com   # then run your agent, then q
   ```

3. **Run it again on the models you are considering.** `--effects` names the
   tools that change something.

   ```sh
   ezswap rerun --models openai/gpt-5-mini,anthropic/claude-haiku-5.5 \
     --effects issue_refund,escalate -- python agent.py
   ```

4. **Read the result.** One row per model: the tasks that ended in the same
   state as the recording, and the turns, tokens, cost and time per task.
   Open a task to see each model's own path.

Your agent's tools run for real on every pass, so point it at a test
environment. If they cannot be run again, `map` replays each recorded turn
on its own and runs no tool. See
[Rerun](https://github.com/metergraph/ezswap/blob/main/docs/rerun.md).

## Reading the map

```sh
ezswap demo --map
```

`demo --map` prints the map of a bundled synthetic support desk with five
parts and one candidate model. It needs no keys, makes no network request
and writes no file. This is its output with `COLUMNS=80` and stdout not a
terminal (so plain ASCII):

```text
A map of a synthetic support desk with five parts, recorded so it needs no keys and no network.
Make one from your own traces:
  ezswap map traces.jsonl --models openai/gpt-5-mini

5 parts | map-traces.jsonl | 2026-10-20 to 2026-10-27 | 20 cases per part
spent $0.016 of $5.00

treatment A openai/gpt-5.4-nano

PART             LABEL           CHANGED   RERUN     COST/CALL  LATENCY
extract-order    beyond noise    9 of 20   1 of 20   -35%       -52%
route-to-team    within noise    4 of 20   3 of 20   -37%       -41%
classify-ticket  within noise    2 of 20   3 of 20   -36%       -33%
summarise-thread too few calls   6 paired, needs 10  -28%       -41%
draft-reply      not comparable  free text           -29%       -45%

WHAT CHANGED
extract-order
  sku       changed 4, rerun 1
  quantity  changed 6, rerun 0
  order_id  changed 1, rerun 0
  call-0003  quantity  5 -> 6
  call-0004  sku       "B-204" -> "B-204B"
  call-0006  quantity  2 -> 3
  call-0008  sku       "B-19" -> "B-19B"
  call-0010  quantity  4 -> 5
  call-0013  quantity  1 -> 2
  call-0015  sku       "C-77" -> "C-77B"
  call-0017  quantity  3 -> 4
  and 1 more
route-to-team
  team    changed 4, rerun 3
  call-0022  team    "support" -> "sales"
  call-0027  team    "support" -> "sales"
  call-0031  team    "billing" -> "support"
  call-0036  team    "billing" -> "support"

CHANGED: cases where the treatment's answer differs from the recorded one.
RERUN: the same for a fresh run of production's own model. A part is beyond
noise when CHANGED exceeds RERUN by a paired sign test at 5%.
This shows where outputs change. It does not say a change is better or worse.
```

How to read it:

- **`CHANGED`**: cases where the new model's answer differs from the
  recorded one.
- **`RERUN`**: cases where a fresh run of production's own model differs
  from the recorded one.
- **`beyond noise`**: `CHANGED` exceeds `RERUN` by a paired sign test at 5%.
  Here the new model changes order extraction (9 of 20 against 1 of 20) and
  leaves routing and classification about as steady as production is by
  itself.
- **`COST/CALL`** and **`LATENCY`**: the new model against a rerun of
  production's.

The map shows where outputs change. It does not say a change is better or
worse. [The sensitivity map](https://github.com/metergraph/ezswap/blob/main/docs/sensitivity-map.md)
explains every rule and the limits of the label.

`ezswap demo` (without `--map`) prints the whole-file report
described [below](#the-report), and `--explore` opens the interactive
explorer.

## Map your own app

A **part** is a place in your app that calls a model. You name it. ezswap
never guesses a name from your prompts.

### 1. Get a trace file

If you already export traces, use them. ezswap reads Langfuse observation
exports, OpenTelemetry GenAI spans, raw provider request and response pairs
(including Helicone and LiteLLM logs) and its own JSONL format, and works
out which one a file is. Name the parts with a `part` field, or point
`--part-key` at a key your records already carry.
[Trace formats](https://github.com/metergraph/ezswap/blob/main/docs/trace-format.md)
says what each must carry.

An export works for `estimate`, `map` and `run`, which replay calls. A
`rerun` runs your agent, so it needs the agent to send its calls through
the recorder.

If you do not, record one:

```sh
ezswap record
```

`record` runs a local proxy on `127.0.0.1:8787`. Point your app's model base
URL at it (`http://127.0.0.1:8787/v1` for OpenAI SDKs) and send the header
`X-Ezswap-Part` with each call to name the part. The proxy forwards every
call to one provider (`--upstream`, default `https://api.openai.com`) and
appends each captured call to `ezswap-out/traces.jsonl`. Your API key passes
through and is never written or shown. The trace file holds prompts and
responses, so keep it out of Git. See
[Recording](https://github.com/metergraph/ezswap/blob/main/docs/record.md)
for SDK settings and limits.

### 2. List the parts and the price

```sh
ezswap estimate ezswap-out/traces.jsonl --map --models openai/gpt-5-mini
```

`estimate --map` lists each part, how it was named, how many cases it has,
which fields it will be compared on and what the map will cost. It makes no
provider call. It writes `ezswap-parts.json` beside the trace file: edit a
name there to rename a part, or give two parts one name to merge them.

### 3. Make the map

```sh
ezswap map ezswap-out/traces.jsonl --models openai/gpt-5-mini
```

`map` asks before spending, replays the latest 20 cases of each part
(`--per-part`) on each model and twice on production's own model, stops at
`--budget` (default $5.00), writes `run.json` and prints the map. Print it
again with `ezswap report ezswap-out/run.json`.

Calls with no part name are grouped by a fingerprint of their system prompt,
forced tool and response schema. Parts whose outputs are free text are
priced and timed but not compared, because the map compares JSON fields. Add
`--judge` to have a judge model (`typesafe-ai/jev` through the Vercel AI
Gateway) compare them by meaning; the replies are then sent to it. See
[judged free-text parts](https://github.com/metergraph/ezswap/blob/main/docs/sensitivity-map.md#judged-free-text-parts).

## Compare models over a whole trace file

`run` answers a different question: over the latest calls in the file,
whatever part they came from, how do cost, latency and outputs differ?

```sh
ezswap estimate traces.jsonl --models openai/gpt-5-mini,anthropic/claude-haiku-4.5
ezswap run traces.jsonl --models openai/gpt-5-mini,anthropic/claude-haiku-4.5 --budget 2.00
ezswap report ezswap-out/run.json
```

- `estimate` says how many calls can be replayed and prices the run. It makes
  no provider call.
- `run` estimates, asks before spending, replays every call on every model
  plus the noise floor, and stops at `--budget` (default $1.00).
- `report` opens the explorer on a finished run. On a run that `map` made,
  it prints the map instead. Add `--html report.html` to any of `run`, `map`,
  `report` or `demo` to write the result as one self-contained page to open
  in a browser.

Models go to an OpenAI-compatible endpoint you bring: OpenRouter (the
default), OpenAI, Vercel AI Gateway, a LiteLLM proxy, Ollama, or any base
URL. Keys are read from environment variables and never written anywhere.

## The report

`run` and `demo` print the report. It opens with one table of cost, quality
and speed for production, production replayed against itself (`itself`, the
noise floor) and each model you tried. The calls whose answers changed
follow. This is `ezswap demo` at 80 columns, without colour:

```text
20 of 22 gpt-4.1-mini calls replayed · traces.jsonl · 28 Oct 2026 · spent $0.013

                   production    itself  A gemini-2.5-flash-l…   B gpt-5.4-nano
COST
  per month            $35.47    $35.51                  $8.54*          $87.05*
  per call           $0.00014  $0.00014              $0.000034*        $0.00035*
QUALITY
  category agrees           —      100%                    90%*            100%
  priority agrees           —       85%                    85%              89%
  JSON parses            100%      100%                   100%              95%*
  cut off                  0%        0%                     0%               5%*
SPEED
  median latency       798 ms     1.0 s                 418 ms            1.8 s*
* further from production than production is from itself

WHAT CHANGED
  ticket-0007  A  priority  medium → high
  ticket-0009  B  priority  medium → high
  ticket-0011  A  priority  high → urgent
  ticket-0012  A  category  bug → outage
  ticket-0016  A  category  billing → bug
  ticket-0017  B  priority  medium → low
  ticket-0018  A  priority  high → urgent

2 calls not replayable, most often: content cut short (1).

itself: gpt-4.1-mini replayed again, the noise floor. Notes: run with --explain.
Explore every call: ezswap report ezswap-out/run.json
```

A `*` marks a figure further from production than production is from
itself. `--explain` prints notes on reading it: what each model ran with,
how cost was estimated, and why calls were not replayed. The explorer
(`report`, or `demo --explore`) adds tabs for the tracked fields, the noise
floor and every call side by side.

The `*` here and the map's `beyond noise` follow different rules. The report
marks one figure at a time when its gap from production is larger than
production's gap from itself. The map labels a whole part with a paired
test. [The noise floor](https://github.com/metergraph/ezswap/blob/main/docs/noise-floor.md)
and [the sensitivity map](https://github.com/metergraph/ezswap/blob/main/docs/sensitivity-map.md)
describe each.

Statistics are presentation, never a verdict. Nothing in the report or the
map says a model is good enough to switch to.

## Privacy and network

ezswap runs on your machine, with no account and your own keys. Its
network traffic is:

- the provider calls you ask for: the calls a `run` or `map` sends, and the
  calls `record` forwards for your app;
- one request to Metergraph's free
  [Pricing API](https://metergraph.dev/docs/reference/pricing-api) when a
  model you name is not in ezswap's bundled price catalog. It carries model
  names only, never a trace, prompt or key, and the answer is cached for a
  day. Turn it off with `--no-price-lookup` or
  `EZSWAP_NO_PRICE_LOOKUP=1`;
- with `--judge` only, the judged requests and free-text replies, sent to
  the judge model through the Vercel AI Gateway;
- only if you turn telemetry on, one anonymous event per command: the
  command, how it ended, counts and public model names. It is off by
  default and never carries a prompt, reply, key, path or private name.
  [Telemetry](https://github.com/metergraph/ezswap/blob/main/docs/telemetry.md)
  lists every field. `ezswap telemetry off`, `DO_NOT_TRACK=1` or
  `EZSWAP_TELEMETRY=0` keeps it off.

ezswap writes three files, all on your machine: `run.json` (a finished run
or map), `traces.jsonl` (what `record` captured) and `ezswap-parts.json`
(part names, beside the trace file). Trace files and `run.json` hold your
prompts and replies, so keep them out of Git.
[SECURITY.md](https://github.com/metergraph/ezswap/blob/main/SECURITY.md)
lists every boundary ezswap keeps.

## Documentation

- [The sensitivity map](https://github.com/metergraph/ezswap/blob/main/docs/sensitivity-map.md): parts, what is compared, the label's rule and its limits.
- [Rerun](https://github.com/metergraph/ezswap/blob/main/docs/rerun.md): running an agent again on other models, end states, and its limits.
- [Recording](https://github.com/metergraph/ezswap/blob/main/docs/record.md): the local proxy, SDK settings, what is written and its limits.
- [Command line](https://github.com/metergraph/ezswap/blob/main/docs/cli.md): commands, options, endpoints, spend and exit codes.
- [Agent skill](https://github.com/metergraph/ezswap/blob/main/skills/ezswap/SKILL.md): instructions for a coding agent. Copy `skills/ezswap` into your agent's skills folder (for Claude Code, `.claude/skills/` in a project or `~/.claude/skills/`) and ask it how to use ezswap, or to run it for you.
- [Trace formats](https://github.com/metergraph/ezswap/blob/main/docs/trace-format.md): what each input format must carry, and how parts are named.
- [The noise floor](https://github.com/metergraph/ezswap/blob/main/docs/noise-floor.md): what it measures in the whole-file report and how to read it.

## Compare models on production traffic

[Try Metergraph on your own traces →](https://app.metergraph.dev/v1/auth/signup?utm_source=github&utm_medium=referral&utm_campaign=ezswap&utm_content=footer)

## Contributing

Issues and pull requests are welcome. See
[CONTRIBUTING.md](https://github.com/metergraph/ezswap/blob/main/CONTRIBUTING.md)
for setup and conventions, and the
[changelog](https://github.com/metergraph/ezswap/blob/main/CHANGELOG.md) for
what changed in each release. Report vulnerabilities privately as described
in [SECURITY.md](https://github.com/metergraph/ezswap/blob/main/SECURITY.md).
Everyone taking part follows the
[code of conduct](https://github.com/metergraph/ezswap/blob/main/CODE_OF_CONDUCT.md).

## License

[Apache-2.0](https://github.com/metergraph/ezswap/blob/main/LICENSE).
