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
5. Writes `<out>/rerun.json` and `<out>/rerun.html`, and prints a table.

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

The page shows every pass's own path for one task, turn by turn, and names
what differs at the end: `never did: escalate (priority urgent, team
security)`, `also did: issue_refund (amount_usd 120, invoice_id INV-1)`.

## Reading it in the terminal

On a terminal, `rerun` ends in an interactive view, and
`ezswap report <out>/rerun.json` opens it again.

- **The passes.** One row per pass: tasks that ended in the same state, and
  turns, tokens, cost and time per task. Up and down choose a pass, and the
  lines below say what it did against the recording: how many tasks ended
  differently, how many took more or fewer turns, and which effect calls it
  never made or also made.
- **A task.** Enter opens the chosen pass's tasks, starting on one that
  ended differently. Every pass's own path is one line
  (`lookup_account → page_security → answer`) with how it ended, and the
  chosen pass is listed turn by turn. Left and right step through tasks,
  `n` goes to the next that ended differently, `o` opens the page.

Without a terminal, both print the table. `report --html FILE` writes the
page.

## The settings file and the guided workflow

`rerun` reads `ezswap.yaml` for `models`, `effects`, `upstream`, `port`,
`out`, `baseline`, `no-noise-floor` and `command`, the line that runs your
agent:

```yaml
models: [anthropic/claude-haiku-5.5, openai/gpt-5.4-nano]
effects: [page_security, issue_refund, escalate]
upstream: https://api.openai.com
command: python agent.py
```

With that file, `ezswap rerun` needs no arguments.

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
- **The final answer's wording is not compared.** Two runs that made the
  same calls and said different things count as the same.
- **One pass per model.** A second pass of the same model differs too: read
  each model against the "again" row.
- **Gemini** names the model in the request path, so the recorder cannot
  swap it.
- **Tasks need a stable id.** Without `X-Ezswap-Trace`, two tasks that open
  with the same user message are one task.
