# Sneat.ai Chatwright end-to-end suite

A Chatwright ([chatwright.dev/runtime](https://github.com/chatwright/runtime-go))
suite that drives a real `claude` process (via the print-mode `claudeprint`
platform) through the `sneat` skill and CLI against a real
`sneat-local-server` (in-memory Sneat, dev auth). It proves the full loop:
utterance → skill → `sneat action new/add/commit` → Action Protocol → real
domain rules → a reply with deep links, and that the entities those links
point at actually exist.

This is a **separate Go module** (`github.com/sneat-co/sneat-ai-backend/e2e`)
because it depends on `chatwright.dev/runtime`, which the root module does
not. It is not part of `go.work` and is not built by the root `go` CI job.

The suite drives the **skill + CLI** path (a real model deciding what to
send). The chat runner's deterministic fast path is a different code path and
is covered by the root module's own tests
(`chatrunner/gateway/fastpath_test.go` and
`facade4sneatai/gateway_runner_test.go`), which assert that a fast-pathed
turn reaches no provider at all.

## Running it

Offline tests (`*_offline_test.go`, run in CI) need nothing beyond `go test`:

```bash
cd e2e
go test ./... -run 'Offline' -count=1
```

The live suite (`TestLive_*`, **not** run in CI) spawns a real `claude`
process per scenario turn and costs real Anthropic API usage. It is gated
behind `SNEAT_AI_E2E=1`:

```bash
export GOMAXPROCS=2 GOFLAGS=-p=2 GOPRIVATE=github.com/sneat-co
SNEAT_AI_E2E=1 SNEAT_AI_E2E_MODEL=haiku \
  go test ./... -run TestLive -skip TestLive_Matrix -count=1 -p 1 -timeout 60m
```

`-skip TestLive_Matrix` matters: `TestLive_Matrix` re-runs the whole headline
set as subtests for its report, so a bare `-run TestLive` runs every
scenario **twice** (once standalone, once again inside the matrix) and can
blow past a `go test` binary timeout — this is what happened on this
module's first full run (see "Live run results" below). Run `TestLive_Matrix`
deliberately, on its own, when you want the table.

Run at most one live `go test` invocation at a time — the harness starts a
real `sneat-local-server` subprocess per test and each scenario spawns a
real `claude` process per turn.

To also append a compact scenario table to `matrix-<model>.md`:

```bash
SNEAT_AI_E2E=1 SNEAT_AI_E2E_WRITE_MATRIX=1 go test ./... -run TestLive_Matrix -count=1
```

## Environment variables

| var | default | meaning |
|---|---|---|
| `SNEAT_AI_E2E` | unset | `1` to run the live suite; otherwise every `TestLive_*` is skipped |
| `SNEAT_AI_E2E_MODEL` | `haiku` | the `--model` passed to every `claude` turn |
| `SNEAT_AI_E2E_WRITE_MATRIX` | unset | `1` to append `TestLive_Matrix`'s table to `e2e/matrix-<model>.md` |
| `SNEAT_GO_DIR` | `/home/ai/projects/sneat-co/sneat-go` | checkout `cmd/sneat-local-server` is built from |
| `SNEAT_CLI` | unset | path to a prebuilt `sneat` binary; skips PATH lookup and build |
| `SNEAT_CLI_DIR` | `/home/ai/projects/sneat-co/sneat-cli` | checkout `cmd/sneat` is built from, if `SNEAT_CLI` is unset and `sneat` is not on PATH |
| `SNEAT_AI_DIR` | `/home/ai/projects/sneat-co/sneat-ai` | the skill plugin directory passed as `--plugin-dir` |

## What is verified

Each scenario in `live_test.go` sends one or more turns to a real `claude`
session (the skill's system prompt matches the working manual harness:
"act on requests directly ... never ask whether to proceed") and asserts
**semantically** (regexes, never exact wording) on:

- a `sneat action commit` Bash tool call happened (`expectSneatCommit`) or
  did not (`expectNoCommit`), read from the emulator's captured tool calls;
- the reply carries a `sneat.app` deep link (`expectLink`/`expectLinks`);
- the entity a deep link points at actually exists, read back from a fresh
  `GET /v0/sneatai/context` / `POST /v0/sneatai/query` call against the
  server — not from the bot's own claim (`verifyLink`, `expectItem`,
  `expectHappening`);
- progressive clarification (`Vasilisa basketball Friday` → question →
  `Every Friday at six` → commit) reuses the *same* `act_…` id across
  `sneat action add` and `sneat action commit`
  (`expectSameActionAcrossAddAndCommit`).

Coverage: simple buy (EN/RU), contact-linked buy, multi-object/multi-contact
buy and grouping, temporal deadlines (EN/RU), birthdays (EN/RU), progressive
clarification, appointment ambiguity, headline weekly recurrence (EN/RU),
correction-amends-the-same-happening, bilingual slot equivalence, mixed
EN/RU input, and validation failure + recovery (unknown contact → corrected
contact).

## Prod-mode follow-up (not covered here)

Every assertion above verifies the entity server-side (`Context`/`Query`
against `sneat-local-server`), not by actually opening the `sneat.app` link
in a browser — that needs a real, authenticated production account and is
out of scope for this in-memory, dev-auth suite. A follow-up prod-mode check
(open each collected link against a real account, assert the page renders
the same entity) is tracked as a separate piece of work.

## Live run results (2026-09-07, model=haiku)

A full run of all 13 `TestLive_*` scenarios (excluding `TestLive_Matrix`)
against `haiku`: **10 passed, 3 failed**. These are genuine findings against
the current skill/prompt behavior with a small model, not test bugs — filed
here rather than papered over by loosening the assertions:

| scenario | result | note |
|---|---|---|
| buy_simple_en/ru, buy_for_contact, buy_multi_objects_contacts, buy_grouped_per_contact, buy_with_deadline_en/ru, birthday_ru, progressive_clarification, headline_recurrence_en/ru, correction_amends_same_happening, bilingual_equivalence, mixed_language | PASS | 12–55s each |
| **birthday_en** | FAIL | The commit succeeded, but the reply carried only the happening link, not the contact link — `"Done! Ivan's (Vanya's) birthday is now set for Friday, September 11.\n\nCheck it in your calendar: https://sneat.app/space/family/rscwc/happening/INuGN"`. The RU variant of the same scenario passed with both links in the same run, so this looks like haiku non-deterministically dropping one of the two links from its summary rather than a structural bug — the server itself always returns both (per `sneat-go/cmd/sneat-local-server/main_test.go`). Worth a skill-prompt tightening ("always include every link from `links` in your reply") if it recurs. |
| **appointment_ambiguity** | FAIL | After "Dentist Friday" → "It's for Vasilisa at 4:30pm", the model called `sneat action add` **twice** for the same `act_…` id (the second call missing `--space`) and never reached `sneat action commit` before the turn budget (`--max-turns 14`) ran out. |
| **validation_failure_recovery** | FAIL | After "Buy socks for Bob" → "I meant Alice", the model repeatedly retried `sneat action add` (5 times, inconsistent `--space` flag) plus a stray `sneat whoami`, then gave up and started a **new** `sneat action new` instead of committing the patched draft — never committed. |

The two `add`-retry failures share a pattern: haiku re-issuing the same
`sneat action add <id> --json ...` call several times, sometimes with and
sometimes without `--space`, before giving up — consistent with the CLI or
skill not making a failed/no-op `add` outcome legible enough for a small
model to correct from. This is the actionable lead for anyone triaging: capture
each turn's full stdout/stderr (not just the Bash *commands*, which is all
`ToolCall.Command` currently exposes) to see what response the model was
reacting to — that requires either exec:tool_result capture in `claudeprint`
(currently not journaled) or a `--verbose`/`--debug` capture on the CLI side.

## Cost discipline

Each live `go test` run spends real Anthropic API usage. Prefer developing
against the offline suite and the fake-`claude` technique in
`harness_offline_test.go`; run the live suite sparingly.
