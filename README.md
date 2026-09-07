# sneat-ai-backend

Backend of **Sneat.ai**: the Action Protocol that lets an AI agent operate
Sneat through natural language safely.

```text
User → Claude Code (skill from sneat-co/sneat-ai) → `sneat action …` (sneat-cli)
     → api.sneat.cloud /v0/sneatai/* (this module, hosted by sneat-go)
     → Listus / Calendarius / Contactus facades (via ports) → configured storage
```

**LLM understands language. Sneat understands Sneat.** The model only turns
an utterance into a *semantic candidate* (`actionspec`); this module resolves
contacts and dates, validates deterministically (`semlint`), asks prioritised
questions, and commits through the owning extensions. Sneat, not the model,
decides commit eligibility.

## Packages

| Package | Role |
|---|---|
| `actionspec` | Semantic model (buy / schedule / birthday), semantic patch `Merge`, machine-readable `Schema` with importance levels and examples |
| `semlint` | Deterministic validator: contact/date resolution, issues, combined questions (EN/RU), `canCommit` |
| `resolve` | Contact resolution: names, Russian declensions/diminutives, transliteration, Mum/Dad/me via relationships |
| `temporal` | Weekday/relative/text date resolution and time normalisation |
| `ports` | Value-only interfaces to Listus, Calendarius, Contactus (adapters live in sneat-go) |
| `facade4sneatai` | Action lifecycle: create / patch / validate / commit / cancel, context, query; audit + idempotent commit |
| `dbo4sneatai`, `dal4sneatai`, `dto4sneatai` | Records, DALgo keys/worker, HTTP DTOs |
| `api4sneatai`, `sneataiext` | Routes `/v0/sneatai/*` and the `extension.Config` for the host |
| `links`, `i18n4sneatai` | Deep links to sneat.app routes; EN/RU wording |

## Lifecycle

`draft → needs_input → validated → committed` (or `cancelled`), keyed by
`act_<id>`. Two modes share one facade:

- **Client-held draft** (default for the CLI): `action_validate` with an inline
  `semantic` is stateless; `action_commit` sends the semantic plus the
  client-generated `act_*` id and the server stores the record at commit time.
- **Server-held draft** (API-direct agents): `action_create`, `action_patch`,
  `action_get`, `action_validate`, `action_commit`, `action_cancel`.

Also: `GET context?spaceID=` (space snapshot), `POST query` (what to buy for
X / before Y), `GET schema`.

## Development

```bash
GOPRIVATE=github.com/sneat-co go test ./...
```

See `docs/mvp-part-2.md` for what was deliberately deferred and why.
