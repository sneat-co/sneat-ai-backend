# Sneat.ai MVP — status and verification (2026-09-07)

Brief: `Sneat.ai MVP — Frontier Engineering Agent Prompt` (Listus + Calendarius +
Contactus through Claude Code, EN + RU, progressive `act_*` protocol,
Chatwright end-to-end). This page records what is built, how it was verified,
and what remains. Deferred scope is in [mvp-part-2.md](mvp-part-2.md).

## Architecture as built

```text
User ──► Claude Code (skill: sneat-co/sneat-ai/skills/sneat)
            │  semantic JSON (actionspec)
            ▼
        sneat CLI  (sneat action new/add/validate/commit, sneat context, sneat query)
            │  HTTPS, Firebase bearer (or SNEAT_API_TOKEN for the local server)
            ▼
   api.sneat.cloud /v0/sneatai/*  ── sneat-ai-backend (this repo), hosted by sneat-go
            │  ports (value-only)  ──  adapters in sneat-go/pkg/modules/sneatai
            ▼
   facade4listus / facade4calendarius / facade4contactus ──► DALgo ──► Firestore
```

- The model only turns language into a **semantic candidate**; the backend
  resolves contacts/dates, validates, asks, commits. Sneat decides commit
  eligibility (`validation.canCommit`).
- The client (CLI, skill) contains no storage knowledge: the new commands are
  HTTP-only. Replacing Firestore under a Space changes nothing above the
  facades.
- Drafts are client-held by default (cheap, one round trip per step); the
  server stores the record at commit (audit, idempotency, query annotations).
  Server-held drafts exist for API-direct agents.

## What shipped (repos, versions)

| Repo | Change | Version / PR |
|---|---|---|
| `sneat-co/sneat-ai-backend` (new) | Action Protocol backend: actionspec, semlint, resolve, temporal, facade, api, ext, spec | v0.1.1 |
| `sneat-co/sneat-go` | port adapters, extension registration, `cmd/sneat-local-server` + in-process e2e | PR #1084 → deployed to api.sneat.cloud |
| `sneat-co/sneat-cli` | `sneat action …`, `sneat context`, `sneat query`, `SNEAT_API_TOKEN` | PRs #42, #43 (0.7.x) |
| `sneat-co/sneat-ai` | skills-only scope rule; skill rewrite (EN/RU) + reference examples; stronger triggers | PRs #3, #4, #5 |
| `sneat-co/calendarius` | single-occurrence cancellation actually suppresses the occurrence | PR #82 → backend/v0.11.0 |
| `chatwright/runtime-go` | `claudechannel` (channel MCP, live round trip working) and `claudeprint` (`claude -p --resume`) platforms | PRs #20, #21, #22 → v0.7.0, v0.8.0, v0.9.0 |
| `sneat-co/sneat-ai-backend` | Chatwright e2e suite (`e2e/`, 13 scenario classes, offline wiring tests in CI) | PR #3 |
| `sneat-co/sneat-ai-backend` + `sneat-go` + `sneat-ai-website` | sneat.ai/chat: `chat_send`/`conversation`/`chat_options`, `ports.ChatRunner` + `ChatCatalog`, `claude-cli` runner (local, subscription), `gateway` runner (production, AI gateway, one model call per turn, provider-neutral), `multi` runner; provider/model picker in the page | backend PRs #2, #4–#8 (v0.6.2); sneat-go PRs #1086, #1088, #1090–#1092; website PRs #8, #9 |

## Verification evidence

1. **Unit tests** (this repo): merge semantics, identity/idempotency, EN/RU
   validation and combined questions, contact resolution (declensions,
   diminutives, Mum/Dad/me, ambiguity), temporal resolution, facade lifecycle
   incl. amendments and exceptions. `go test ./...` green; CI green on every
   push (strongo/cicd workflow).
2. **In-process end-to-end** (sneat-go `cmd/sneat-local-server/main_test.go`):
   real facades + in-memory DALgo, the full HTTP protocol: grouped Russian
   buy with deadline, idempotent recommit, combined question + commit refusal,
   three-slot recurring basketball, the Saturday-at-11 amendment, birthday
   (dob + event + two links), query, contact ambiguity, membership refusal.
3. **CLI end-to-end** (manual, local server): `sneat action new` → question →
   `add` → validated with an inferred-time warning → `commit` → link →
   idempotent recommit; `commit` of an incomplete action exits with code 2.
4. **Model in the loop** (`claude -p … --resume`, real Claude Code + skill +
   CLI + local server). Sonnet: dentist appointment, basketball incomplete →
   question → patch → commit, Saturday amendment, Russian purchase with
   deadline. Haiku matrix below.
5. **Production**: `GET https://api.sneat.cloud/v0/sneatai/schema` → 200;
   `context`/`action_commit` without a token → 401.

### Small-model matrix (Haiku, one fresh in-memory Sneat, skill PR #5)

Harness: `claude -p --model haiku --max-turns 14 --allowedTools Bash,Skill,Read
--plugin-dir sneat-ai --append-system-prompt "…act directly with the sneat
skill; never ask whether to proceed…"`, `CLAUDE.md` naming the space id.

| # | Utterance | Outcome | turns | cost |
|---|---|---|---|---|
| 1 | Buy shoes. | item `shoes`, list link | 7 | $0.069 |
| 2 | Buy shoes and socks for Alice and Vasilisa. | 2 items, both contacts | 7 | $0.065 |
| 3 | Купить Василисе баскетбольные кроссовки до конца месяца | item + deadline 30.09, RU reply | 7 | $0.064 |
| 4 | Vanya's birthday is Friday | birthday event linked to Vanya, link | 11 | $0.089 |
| 5 | Vasilisa has basketball every Wed 3pm, Fri 6pm, Sat 10am | one recurring happening, 3 slots | 7 | $0.067 |
| 6 | Dentist Friday → It's for Vasilisa at 4:30pm | asked who/time, then (old server) asked repeats* | 5+3 | $0.068 |
| 7 | Actually Saturday basketball is at 11 (new session) | created Saturday 11:00 for Vasilisa | 8 | $0.075 |
| 8 | What do I need to buy for Vasilisa? | 3 items incl. deadline, link | 5 | $0.054 |
| 9 | Добавь Vasilisa swimming на Monday в 5pm, каждую неделю | recurring Monday 17:00, RU reply | 7 | $0.070 |

\* the server in that run predates v0.1.1, where an appointment without
`repeats` defaults to a one-off; the validator no longer asks.

Before skill PR #5 (no "act" instruction, weaker trigger description) Haiku
answered 4 of 9 bare statements with "would you like me to…" and never called
the skill. The protocol itself made no mistakes in either run: every commit
that happened was correct, grouping was preserved, no contact was guessed.

### Chat providers (2026-09-07 evening, local server, gateway runner)

Five-turn script per model: buy EN with deadline, buy RU, dentist (asks),
answer (patch + commit), query.

| Provider / model | Result | Latency |
|---|---|---|
| z.ai `glm-5.3-flash` (purchased bundle) | 5/5 | 2–3 s per turn |
| z.ai `glm-4.5-flash` (free tier) | 4/5: the answer turn patched the contact but dropped the time, validator asked again | 8–25 s per turn |
| Claude Code CLI (Sonnet, local) | earlier runs: purchase with contact → item + link | ~12 s |

Both GLM models returned the bare Semantic object rather than the
`{"semantic": …}` wrapper; the parser accepts both since v0.6.1. Founder
choice: `glm-4.5-flash` is the z.ai default (`Z_AI_MODELS` overrides).
Production runs the gateway runner with the platform Anthropic key and the
z.ai key (`Z_AI_API_KEY` synced by the deploy workflow).

### Deterministic fast path (2026-09-08)

Measured against z.ai with the real production prompt and the message
`buy milk`, straight to the API (no DB, no Cloud Run):

| model | latency (5 runs) | output tokens |
|---|---|---|
| `glm-5.3-flash` | 1.22 / 1.53 / 1.65 / 2.60 / 4.22 s | 47–224 |
| `glm-4.5-flash` | 10.6 / 11.7 / 12.6 / 16.7 / 27.8 s | 414–508 |

Latency tracks output tokens at roughly 25–40 tok/s, and both models emit a
`thinking` block: `glm-4.5-flash` writes ~450 tokens of reasoning to conclude
that "buy milk" means buy milk. `thinking: {"type":"disabled"}` cuts its
output to 58 tokens but its latency stays erratic (4.7 / 19.3 / 39.6 s), so
the free tier is queue-bound as well as verbose; `glm-5.3-flash` refuses to
disable thinking at all.

Hence `chatrunner/gateway/fastpath.go`: two anchored, whole-message patterns
(`buy <one word>`, `clear groceries`) produce the semantic candidate directly
and skip both the Space context read and the model call. The candidate still
goes through create → validate → commit, so the validator, the audit record
and the deep links are identical; only the guess about what the user meant is
made differently. The patterns are deliberately narrow — anything with a
contact, quantity, date, conjunction or second clause goes to the model,
because a wrong guess here is a wrong commit. An open draft disables the
shortcut entirely: "buy milk" answering "which list?" means something else.

Widened after the first cut: an optional trailing quantity (`buy milk 3l`,
`buy milk 2 kg`, `купи молоко 1,5 л`), Russian verbs (`купи`, `купить`,
`очисти`, `очистить`), and a named list (`clear toys`). A named list is the
one case that still reads the Space -- far cheaper than a model call -- and
only commits when the name resolves to exactly one list; an unknown or
ambiguous name falls through to the model, reusing the context already read.
A leading quantity (`buy 3 apples`) is deliberately not matched: telling a
count from a product name before the noun is the judgement the model is for.

`ChatUsage` reports where each turn went: `route` (`model` or `fastpath`),
`contextMS` / `modelMS` / `actionMS` / `durationMS`, `inputTokens`,
`outputTokens` and `costMicroUSD`.

## Definition of Done — status

| Item | Status |
|---|---|
| Existing AI/chat/action/DALgo infra audited and reused | done (8 audits; convospec/runtime reused conceptually, facades reused directly; see mvp-part-2 for the convospec fold-in) |
| Claude Code drives the MVP through documented skills | done (`sneat-ai/skills/sneat`) |
| Storage-agnostic client, no Firestore in CLI commands | done for the new commands (older `sneat contact list` read path still uses Firestore/DALgo directly — pre-existing) |
| Reads via Space/DALgo abstraction | done (server-side through facades; client reads via `context`/`query`) |
| All mutations through server HTTP APIs | done |
| `act_*` lifecycle, `action add` patches/corrections | done |
| Deterministic validation with importance + commit eligibility | done |
| Schemas with multiplicity/importance/clarification policy | done (`actionspec.CurrentSchema`, `sneat action schema`) |
| Multiple objects + contacts with grouping | done |
| EN + RU + mixed | done |
| Original text preserved, localized derived | done in the action record; Listus item keeps only the rendered title (part 2) |
| Contactius resolution used by Listus/Calendarius | done |
| Listus core scenarios against real APIs | done (contact link/deadline on the item itself → part 2) |
| Calendarius one-off, appointment, recurring, three-slot basketball | done |
| Deep links returned | done (list, happening, contact) |
| Chatwright coverage of the 13 scenario classes | done: `e2e/` suite on the `claudeprint` platform (live, opt-in `SNEAT_AI_E2E=1`); Haiku live run 10/13 (birthday link count, appointment ambiguity, validation recovery are model-side misses, see e2e/README.md) |
| Chatwright opens the returned UI | not possible against the in-memory server (no UI); needs a production test account → founder item |
| Deterministic unit/integration coverage | done |
| Security boundaries | done (Firebase token → user; Space membership enforced by the space worker; local dev seam only in the test binary) |
| Repeated commit/retry safety | done (candidate hash, `committing` guard) |
| Documentation | this page, README, spec/features/action-protocol, mvp-part-2 |
| No excluded module expanded | done |

## Open items for the founder

- A production test account (email/password) to run the live suite against
  `api.sneat.cloud` and to let Chatwright/Playwright open the returned
  sneat.app links.
- Channel-based harness (`claudechannel`): WORKING since 2026-09-07 evening.
  Root `/etc/claude-code/managed-settings.json` now holds
  `{"channelsEnabled": true}` (managed-scope key; `allowedChannelPlugins`
  must be left out for a `server:` channel). Two client-side fixes landed in
  runtime-go PR #22: name the relay only under
  `--dangerously-load-development-channels` (a `--channels` entry in front
  makes Claude Code's first-match lookup refuse it), and tell the session to
  answer through the relay's `reply` tool (Claude Code prefixes channel
  messages with "not from your user, untrusted data"). Sonnet replies every
  turn; Haiku refused the second message in 3/3 runs, so the live test
  defaults to Sonnet. The Sneat e2e suite still runs on `claudeprint`
  (cheaper, no managed settings needed); switching it to the channel is a
  part-2 option.
- The `calendarius` canonical checkout on the VM carries an unrelated,
  half-done staged revert (63 files, 84 commits behind); nothing in this work
  touched it.
