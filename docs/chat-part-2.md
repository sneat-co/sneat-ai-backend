# Chat part 2 — production ChatRunner (SHIPPED as `chatrunner/gateway`)

> Status 2026-09-07: implemented in `chatrunner/gateway`. It differs from the
> sketch below in one deliberate way: the gateway client is text-only, so the
> runner asks the model for the semantic JSON candidate (or a query, or a
> plain reply) and drives the facade itself — create/patch → validate →
> ask or commit — instead of model-side tool use. One model call per turn,
> deterministic replies from the validator/commit summary, EN/RU from the
> existing i18n. Any provider behind `aigateway.Client` works (the host wires
> Anthropic today; an Anthropic-compatible endpoint such as z.ai is an env
> change in the host).


Part 1 (this change) ships `chat_send`/`conversation` over the Action
Protocol backend and one `ports.ChatRunner`: `chatrunner/claudecli`, which
spawns the local `claude` CLI per turn — a real agent loop, but one that
needs a Claude Code subscription and a local process per turn. That is fine
for local development and demos; it is not the production shape.

## What part 2 builds: `chatrunner/anthropic`

An in-process `ports.ChatRunner` that:

1. Calls the Anthropic Messages API directly through
   `sneat-go/pkg/ai`'s `aigateway.Client` (SDK-free, already metered
   per-product/per-user — see the `ai-gateway` memory note), instead of
   shelling out to `claude`.
2. Generates tool-use (function-calling) definitions from
   `actionspec.CurrentSchema()` — one tool per action kind (buy, schedule,
   birthday, …) plus `sneat_context` and `sneat_query`, mirroring what the
   `sneat` skill exposes to Claude Code today.
3. On a tool call, invokes `facade4sneatai` directly (CreateAction /
   PatchAction / ValidateAction / CommitAction / Context / Query) instead of
   going through the CLI → HTTP → facade path — the runner already *is* the
   backend process, so the extra hop is pure overhead and an extra
   auth/network failure mode.
4. Loops turns (tool call → tool result → next model turn) until the model
   returns a plain text reply or a turn/cost budget is hit, then returns a
   `ports.ChatTurnResponse` exactly as claudecli does today (Reply,
   ActionIDs, Links, ToolCalls, Usage) — the facade's `SendMessage` does not
   change at all.
5. Needs no per-conversation OS workdir, `claude` binary, or Claude Code
   subscription — it authenticates to Anthropic with the product's own API
   key via aigateway, and per-user cost metering already exists there.

## Why this is out of scope now

- It duplicates real design work (tool schema generation, the turn loop,
  prompt/system-message parity with the `sneat` skill's EN/RU behaviour)
  that deserves its own spec and adversarial review, not a rushed addition
  to a chat-wiring change.
- `chatrunner/claudecli` already proves the `ports.ChatRunner` seam end to
  end (facade → runner → reply, with real tool use), so `chatrunner/anthropic`
  is a drop-in replacement later, not a redesign.

## Wiring, when it lands

`sneataiext.Dependencies.ChatRunner` already accepts any `ports.ChatRunner`;
swapping the local server's `claude-cli` runner for `anthropic.New(...)` in
production is a one-line change in the host (sneat-go), gated the same way
`SNEAT_AI_CHAT_RUNNER` selects `claude-cli` today.
