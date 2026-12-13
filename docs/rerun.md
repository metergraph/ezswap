# Rerun: the same agent on another model

`map` replays recorded turns one at a time, each from the recorded history.
That shows where a model would decide differently at a turn. It cannot show
what happens next, because the model never takes a turn of its own.

`rerun` lets it. It runs your agent again, once per model, and compares
every task from start to finish.

```sh
ezswap rerun --models anthropic/claude-haiku-5.5,openai/gpt-5.4-nano \
  --effects page_security,issue_refund,escalate \
  -- python agent.py
```

## What it does

1. Starts the recorder (`--upstream`, `--port` and `--out` as for `record`).
2. Runs your command once with nothing changed. That pass is your own model
   run again, the noise to read the others against. `--no-noise-floor`
   skips it.
3. Runs your command once per model. The recorder rewrites the `model` of
   each request on the way through, so your agent's code does not change.
4. Reads `<out>/traces.jsonl` as the recording every pass is compared with.
   `--baseline FILE` names another. With no recording, the first pass is one.
5. With `--judge`, asks a judge model whether each final answer says the
   same as the recording's (see below).
6. Writes `<out>/rerun.json` and `<out>/rerun.html`, and prints a table.

Your command must send its calls through the recorder, as it does for
`record`: its base URL is `http://127.0.0.1:8787/v1`. The command also gets
`EZSWAP_BASE_URL` and `EZSWAP_MODEL` in its environment.

**Your agent's tools run for real on every pass.** `rerun` asks before it
starts. Point the agent at a test environment, or at tools that are safe to
call again.

## What is compared

Calls are grouped into tasks by trace id (the `X-Ezswap-Trace` header), or,
without one, by the first thing the user said. A task is matched across
passes by that id.

```text
48 tasks, per task. A task ends in the same state when the same calls were made to: page_security, issue_refund, escalate.

                              SAME END STATE  TURNS  TOKENS     COST  TIME
claude-sonnet-5.5 (recorded)                    2.9    5146    $0.01  5.5s
claude-sonnet-5.5 again             45 of 48    2.9    5060    $0.01  5.4s
claude-haiku-5.5                    36 of 48    2.9    5162  $0.0007  3.4s
gpt-5.4-nano                        26 of 48    3.4    2210  $0.0006  2.9s
```

- **Same end state.** The task made the same set of tool calls as the
  recording, in any order, and both ended with an answer. A call is a tool
  and its arguments, without the arguments written as prose.
- **`--effects`** names the tools that change something. Only their calls
  count, so an extra lookup is not a different end state. Without it, every
  tool counts.
- **Turns, tokens, cost and time** are means per task, from what each call
  reported. Cost comes from the endpoint when it reports one, else from the
  price catalog.

## What the page shows

The page has four sections, and the terminal view has the first three as
panels.

**Path.** Every task is a line. It starts on the recording's path and
leaves it at the first turn where the model called other tools than the
recording did at that turn. At the end it joins the tasks that ended in the
same state, or the ones that did not. A task can leave the path and still
end in the same state, so the section counts three groups: stayed on the
path, left it and ended the same, ended differently. The last group is
split into tasks that did less than the recording, did more, or did the
same work another way (another team, another amount), and names the calls:
`never did: escalate 17`, `also did: issue_refund 2`.

On the page the lines are drawn a turn at a time, for every model at once
and for the chosen model at full size. **Replay** draws them again.

**Performance.** A chart puts every pass at the share of tasks that ended
in the same state, against the share of the recording's cost it saves per
task. Saving grows to the right, so the top right is the place to be, and
each point has its verdict's colour. A dashed box marks the target: at
least `min-saving-percent` saved (default 50), and at least 100 minus
`close-percent` of tasks ended the same (75 by default). Below it, one table of turns, tokens, cost
and time for one task, each against the recording. Turns, tokens and cost
are means. Time is the median, with the 95th percentile beside it. Then on
how many tasks the model took more turns than the recording, and fewer.

**End state.** How many tasks ended in the same state as the recording,
and, with a judge, how many final answers tell the user the same thing as
the recording's. When some task did not end with an answer, a column says
how many did and how the others ended: on a tool call with no answer, cut
off at the output limit, or refused.

**Task replayer.** One task: every pass's own path, turn by turn, and what
differs at the end.

## Comparing the final answers

`--judge` asks a judge model about each task's final answer beside the
recording's: do they give the same facts, commitments and next steps?
Wording, tone and length do not count. An answer that matches word for word
is not sent.

```sh
ezswap rerun --models openai/gpt-5.4-nano --judge -- python agent.py
ezswap judge ezswap-out/rerun.json    # a rerun already made
```

The question is a setting, `--judge-question` or `judge-question:` in
`ezswap.yaml`:

| Value | Two answers are the same when |
|---|---|
| `outcome` (the default for a rerun) | They report the same actions taken, decisions and findings. Offers of more help and suggested next steps do not count. |
| `strict` (the default for `map`) | They give the same facts, commitments and next steps. |
| a sentence of your own | The judge decides by that sentence, such as `Both replies quote the same refund amount.` |

An agent's last message closes with offers and suggestions that vary from
run to run of one model, which is why a rerun asks about the outcome. The
rerun file records the question, and the page and the terminal view show
it. Asking another question drops the old verdicts and judges again.

It needs `AI_GATEWAY_API_KEY`, as `map --judge` does, and sends the task's
first message and both answers to the AI Gateway. Answers already judged
are not asked about again.

Read the result against the "again" row. The recorded model, run a second
time, words its answer differently and often promises a different next
step, so its own answers do not all count as the same.

## Reading it in the terminal

On a terminal, `rerun` ends in an interactive view, and
`ezswap report <out>/rerun.json` opens it again.

- **The panels.** `1`, `2` and `3` (or Tab) choose Path, Performance and
  Finish. Each has one row per pass. The path panel shows how many tasks
  are still on the recorded path after each turn, then how many ended in
  the same state, and draws a turn at a time; `r` draws it again. The
  performance panel puts every pass on a chart, tasks that ended in the
  same state against cost saved per task, with the target box, above the
  table of turns, tokens, cost and time. A short screen shows the table
  alone. Up and down choose a pass, and the lines below say what it did
  against the recording.
- **A task.** `t` (or Enter) opens the chosen pass's tasks, starting on one that
  ended differently. The task is a table: a row per pass, a column per
  turn holding the tools called at it, then the pass's turns, tokens, cost
  and time. A turn that called other tools than the recording did is in
  colour, and the line under a row says how the pass ended. The chosen
  pass is then listed turn by turn with its arguments. Left and right step
  through tasks, `n` goes to the next that ended differently, `o` opens
  the page.

- **The settings file.** `c` opens `ezswap.yaml` in your editor
  (`$VISUAL`, then `$EDITOR`, then `vim`). When you close it, the view
  reads `close-percent` and `min-saving-percent` again and changes its
  marks, sentences and chart in place. Other settings apply to the next rerun.

Without a terminal, both print the table. `report --html FILE` writes the
page.

## The settings file and the guided workflow

`rerun` reads `ezswap.yaml` for `models`, `baseline-model`, `effects`,
`upstream`, `port`, `out`, `baseline`, `no-noise-floor`, `judge`,
`judge-question`, `close-percent`, `min-saving-percent` and `command`, the
line that runs your agent:

```yaml
models:
  baseline: anthropic/claude-sonnet-5.5
  candidates:
    - anthropic/claude-haiku-5.5
    - openai/gpt-5.4-nano
effects: [page_security, issue_refund, escalate]
upstream: https://api.openai.com
command: python agent.py
close-percent: 25
min-saving-percent: 50
```

With that file, `ezswap rerun` needs no arguments.

### The baseline model

`models` is a list of the models to try, or a baseline and its candidates
as above. `--baseline-model` is the same setting as a flag.

With no baseline named, the baseline is whatever model your agent's command
runs on: the recording was made on it, and the pass that runs your agent
unchanged is its second run.

With a baseline named, ezswap sends the baseline's passes to that model
whatever model your agent asks for, as it does for the candidates. So the
command no longer decides the baseline. Every recorded call must match
the named model. If any call uses a different model or lacks a model name,
ezswap explains why and records a fresh baseline for an automatic recording
in `<out>`. It rejects a mismatched file supplied with `--baseline`.

With a matching recording and `--no-noise-floor`, only candidate calls go
to the upstream, so it need not serve the baseline model. The baseline
cannot also be a candidate.

The commands that replay a recording (`map`, `run`, `estimate`) take the
candidates and ignore the baseline: their baseline is the model in the
trace file.

## The sentence per model

Each model gets one sentence and one mark, read against the recorded model
run a second time:

| Mark | Sentence | When |
| --- | --- | --- |
| ✓ | No more different than a second run | It ends no more tasks differently than the second run of the recorded model does. |
| ● | Close, not like-for-like | It ends more tasks differently than that, but at most `close-percent` of its tasks. |
| ✕ | Not a like-for-like swap | It ends more tasks differently than that, and more than `close-percent` of them. |

`--close-percent N` (`close-percent:` in `ezswap.yaml`) sets the share, from
0 to 100. The default is 25, and 0 means no model is called close. It is
read when a result is opened as well as when it is made, so changing it in
the settings file changes what `ezswap report rerun.json` shows, without
another rerun. "Close" is a threshold you chose, not a finding: it says how
many tasks differ, never that the difference is acceptable.

No sentence recommends a model. The first says the test found no more
difference than the recorded model shows against itself, which with few
tasks is weak evidence that there is none. Open the tasks before you
switch.

`--min-saving-percent N` (`min-saving-percent:`) is the least a model must
save per task, against the recording's cost, to sit in the chart's target
box. It moves the box and nothing else: it does not change a sentence or a
mark. It is read when a result is opened, like `close-percent`.

A settings file can come with a repository you cloned, so `rerun` treats
its `command` and `upstream` with care. It always shows the command it will
run and the host that will receive your agent's API key, says when either
came from the file, and then asks. `--yes` does not skip that question for
a command or an upstream from a file. Without a terminal, pass them on the
command line. The guided workflow
(`ezswap` with no command) offers **Rerun** on its first screen and again
after Record, with the command filled in. With no `models` in the file it reruns on the models it
would suggest for reducing cost.

## Limits

- **It says the end state differs, not that it is worse.** A model that
  never escalated may have been right.
- **The final answer does not count towards the end state.** Two runs that
  made the same calls and said different things end in the same state.
  `--judge` compares the answers separately, and says whether they match
  the recording's, not whether either is good.
- **Leaving the path is not a fault.** It means other tools at a turn. The
  end state says whether that mattered.
- **One pass per model.** A second pass of the same model differs too: read
  each model against the "again" row.
- **Gemini** names the model in the request path, so the recorder cannot
  swap it.
- **A provider's own API takes its own models.** With `--upstream
  https://api.openai.com`, `openai/gpt-5-mini` is sent as `gpt-5-mini`, and a
  model from another creator is refused. To compare across providers, send
  the agent's calls through a gateway.
- **No budget.** A rerun spends what your agent spends, and `--budget` is
  refused rather than ignored.
- **Tasks need a stable id.** Without `X-Ezswap-Trace`, two tasks that open
  with the same user message are one task.
