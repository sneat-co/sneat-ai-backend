---
format: https://specscore.org/feature-specification
status: Implementing
---

# Feature: Action Protocol

> [SpecsCore.**Studio**](https://specscore.studio): | [Explore](https://specscore.studio/app/github.com/sneat-co/sneat-ai-backend/spec/features/action-protocol?op=explore) | [Edit](https://specscore.studio/app/github.com/sneat-co/sneat-ai-backend/spec/features/action-protocol?op=edit) | [Ask question](https://specscore.studio/app/github.com/sneat-co/sneat-ai-backend/spec/features/action-protocol?op=ask) | [Request change](https://specscore.studio/app/github.com/sneat-co/sneat-ai-backend/spec/features/action-protocol?op=request-change) |
**Status:** Implementing
**Source Ideas:** —

## Summary

A progressive, deterministic protocol through which an AI agent operates Sneat: the agent submits a
language-independent *semantic candidate* (`actionspec`), Sneat resolves contacts and dates, tells the
agent what is missing or ambiguous with prioritised questions, accepts semantic patches against the
same `act_*` identifier, and commits only when its own validation allows it — through the owning
extensions (Listus, Calendarius, Contactus), never through storage directly.

## Problem

Natural-language requests are incomplete and ambiguous ("Vasilisa basketball Friday"). A small model
must not guess who Vasilisa is, which Friday, or whether it repeats, and must not reconstruct the whole
request after every answer. Sneat, not the model, knows the Space's contacts, lists and calendar and
must be authoritative about what may be committed.

## Behavior

### Lifecycle

#### REQ: action-id-lifecycle

An action MUST be identified as `act_<id>` in every API, record, log and CLI output and MUST move
through `draft → needs_input → validated → committed` (or `cancelled`). `committing` is a transient
guard state that refuses concurrent commits of the same action for two minutes.

#### REQ: semantic-patch

`action_patch` (and a client-held `commit` with a new candidate) MUST merge semantically: scalars
replace, objects/contacts/slots/exceptions merge by key (text, mention or contact id, weekday or
date), a later `{"time":"19:00"}` corrects an earlier `{"time":"18:00"}`, and resolved values are
recomputed. The agent never needs to resend fields it did not change.

#### REQ: two-draft-modes

The protocol MUST support client-held drafts (`action_validate` with an inline candidate is
stateless; `action_commit` carries the candidate plus a client-generated id and the server stores the
record at commit time) and server-held drafts (`action_create`/`action_patch`/`action_get`) with
identical validation and commit semantics.

### Validation

#### REQ: deterministic-validation

Validation MUST be deterministic and MUST return, per issue: a stable code, severity
(`error|ask|warn|info`), the JSON path, the field importance
(`required|strongly_recommended|recommended|optional`), a message in the response language, and
options when a choice exists. `canCommit` MUST be false while any `error` exists or any `ask` of
importance `required` or `strongly_recommended` is unanswered.

#### REQ: prioritised-combined-questions

Questions MUST be ordered by priority (unresolved people first, then when, then time and recurrence)
and MUST be combined where natural ("What time is basketball on Friday, and is it every week or just
this once?"). Recommended fields MUST be asked only when no blocking question remains and MUST be
marked non-blocking. Optional fields MUST never be asked proactively.

#### REQ: contact-resolution

Contact mentions MUST be resolved server-side against the Space: exact names, nicknames and
diminutives, Cyrillic/Latin transliteration, Russian declensions, relationship words (mum/dad/wife/
me and their Russian forms) through relationship edges plus gender. Exactly one match resolves;
several matches produce an `ask` with options; none produces an `ask`. A contact MUST never be chosen
arbitrarily.

#### REQ: temporal-resolution

Dates given as weekday codes, relative tokens, ISO dates, cross-domain anchors (`birthdayOf`,
`nextOccurrenceOf`) or a small bilingual text vocabulary MUST be resolved to absolute dates in the
Space timezone. Times MUST be normalised to HH:MM; an ambiguous bare hour 1–7 is read as afternoon
and reported as a `warn`. Recurrence MUST never be inferred: a weekday-only slot asks whether it
repeats.

### Commit

#### REQ: authoritative-commit

Commit MUST refuse (HTTP 400, with the first pending question) unless `canCommit` is true, and MUST
mutate only through the owning extensions' facades via host-provided ports. Every successful commit
MUST return the created/updated entities and Sneat UI deep links (`/space/{type}/{id}/list/…`,
`/happening/{id}`, `/contact/{id}`).

#### REQ: idempotent-commit

Committing an action again with the same candidate as received MUST return the stored result without
mutating anything. Patching a committed schedule and committing again MUST amend the existing
happening (slot update, per-date move or cancellation) instead of creating a new one.

#### REQ: audit

The action record MUST retain utterances, every patch, the latest validation, every commit result
(entities, links, candidate hash, happening id) and timestamps, scoped to the Space and readable only
by its members.

### Language

#### REQ: language-policy

Text objects MUST keep the original wording and language; `localized` variants are derived. The
response language MUST be the message language when known, else the Space's preferred locale, else
English; English and Russian are first-class.

## Acceptance Criteria

### AC: incomplete-schedule-progresses-to-commit

Given a Space with a contact Vasilisa
When the agent submits `schedule{activity: basketball, contacts:[Vasilisa], slots:[{weekday: fr}]}`
Then validation returns `needs_input` with one combined question about time and recurrence
(`action-protocol#req:prioritised-combined-questions`)
And a patch `{slots:[{weekday: fr, time: "6", repeats: weekly}]}` on the same `act_*` validates with a
`warn` that 6 was read as 18:00 (`action-protocol#req:temporal-resolution`)
And commit creates one recurring happening with Vasilisa as participant and returns its deep link
(`action-protocol#req:authoritative-commit`)
And a second commit returns `idempotent: true` (`action-protocol#req:idempotent-commit`).

### AC: ambiguous-contact-is-asked

Given two contacts named Alice
When the agent submits `buy{objects:[socks], contacts:[Alice]}`
Then validation returns one blocking question with two options and `canCommit` false
(`action-protocol#req:contact-resolution`).

## Open Questions

- Fold `actionspec` into `sneat-go-core/convospec` so the Telegram runtime shares one schema (part 2).
- Listus item ↔ contact link and due date through linkage instead of title rendering (part 2).

---
*This document follows the https://specscore.org/feature-specification*
