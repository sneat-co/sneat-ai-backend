# Sneat.ai MVP — what moved from part 1 to part 2, and why

**Founder direction (2026-09-07):** part 1 must work with the Sneat modules
exactly as they are today. No changes to Listus, Calendarius, Contactus or the
shared core modules. Parallel work on happenings + Debtus and on the linkage
system (linking to list items) is expected to provide what part 2 needs.

Part 1 therefore consists only of: the new `sneat-ai/backend` module (Action
Protocol, semantic schema, validation, contact resolution, commit through
existing facades), its wiring in `sneat-go`, the `sneat action` CLI family,
the Claude Code skill, and Chatwright/E2E coverage.

## Deferred items

### 1. Listus: contacts and deadlines on list items

**What part 1 does.** "Buy shoes for Vasilisa by Friday" is fully understood,
resolved and validated: the `act_*` record stores the object `shoes`, the
resolved contact ID of Vasilisa and the resolved date. On commit the item is
created in the `buy!groceries` list (or the requested list) with the title
rendered as `shoes for Vasilisa` / `ботинки для Василисы` (rendered in the
utterance language, configurable via `TitleWithContacts` in the commit policy).
The deadline is kept only in the action record and echoed in the reply; the
list item itself has no deadline field.

**Why deferred.** `dbo4listus.ListItemBase` has no contact reference for
`buy`/`do` items (`WatchWith` exists only for `watch` lists), no due date
(`DateTask` is `do`-list-only and requires a Calendarius happening), and no
original-language/localized title fields. Adding them is a Listus model +
API + UI change, which is exactly the kind of module modification part 1
excludes. The linkage expansion in flight is expected to make "item → contact"
a standard `linkage` edge instead of a Listus-private field.

**What part 2 needs.**
- Linkage: a list item addressable as `ItemRef{ExtID: listus, Collection:
  lists, ItemID: <listID>, SubPath: items/<itemID>}` with `RelatedItem` edges
  to `contactus/contacts/<contactID>` (role e.g. `for`). If the parallel linkage
  work lands this, the commit step switches from title rendering to
  `Linkage.AddRelationshipAndID` and the title returns to the bare noun.
- A due date on any list item: either a plain `dueDate` (YYYY-MM-DD) on
  `ListItemBase` accepted by `list_items_create`, or `DateTask` generalised
  beyond `do` lists. Then the commit step writes the resolved deadline.
- Original language + localized titles: `lang` and `localized{lang: title}`
  on `ListItemBase`, so an English-speaking member sees `milk` under
  `молоко` instead of only the original. Until then the action record keeps
  `localized` and the reply shows both.
- A `GET /v0/listus/get_list` route (the `GetList` facade exists but is not
  routed). Part 1 reads lists through the `sneatai/context` and
  `sneatai/query` endpoints, whose Listus port adapter calls the facade
  in-process, so no client needs the route yet.
- Listus UI: render the linked contacts and the due date on the item row.

### 2. Semantic schema folded into `convospec`

**What part 1 does.** The semantic action schema (nested objects, plurality,
importance levels `required | strongly_recommended | recommended | optional`,
ask priority, inference policy) lives in `sneat-ai/backend/actionspec` and
is exported by `GET /v0/sneatai/schema` and `sneat action schema`.

**Why deferred.** `sneat-go-core/convospec` (the existing Typed Action
Specification used by the Telegram conversational runtime) only knows flat
scalar arguments and a binary `required`. Extending it is a core-module
change; part 1 must not depend on releasing one. Keeping the schema in the
product module also lets it evolve with the protocol during the MVP.

**What part 2 needs.** Add to `convospec.ArgDef`: `ArgTypeObject`,
`ArgTypeObjectList`, `Fields []ArgDef`, `Importance`, `AskPriority`, `Infer`,
`Clarify`; make `ValidateArgs` recursive; add a JSON-Schema exporter. Then
`actionspec` becomes a `convospec.Catalog` and the Telegram runtime, the CLI
and the skill share one definition (the `SpecJSON` seam already exists).

### 3. Calendarius conversational contract

**What part 1 does.** Recurring multi-slot happenings ("basketball every
Wednesday 15:00, Friday 18:00, Saturday 10:00") and per-date corrections are
created/updated through the existing `facade4calendarius` functions
(`CreateHappening` with a multi-slot `HappeningBrief`, `UpdateHappeningSlot`,
`AdjustSlot`). No Calendarius change was needed: the data model already
supports this shape.

**Why deferred.** The existing `convo4calendarius.Service` contract (used by
the Telegram runtime) cannot express recurrence or corrections. Extending it
is a Calendarius contract change; part 1 reaches the facades through
`sneat-go` port adapters instead.

**What part 2 needs.** Extend `convo4calendarius.CreateEventRequest` with
recurring slots and add an `AdjustOccurrence`/`UpdateSlot` method, so the
Telegram bot and Sneat.ai share the same calendar contract; then retire the
duplicated `botservice4calendarius` / `convoservice4calendarius`
implementations.

### 3b. Cancelling a single occurrence ("And not this Saturday")

**What part 1 does.** Per-date *moves* ("this Saturday at 12") are committed
through `AdjustSlot`. A `cancel: true` exception is refused by the validator
with issue code `unsupported` and a bilingual explanation, so the agent tells
the user instead of pretending.

**Why deferred.** `SlotAdjustment.Cancellation` exists on the Calendarius
record, but `facade4calendarius.AdjustSlot` only writes `Adjustment`; there is
no facade or route that records a per-date cancellation.

**What part 2 needs.** A `CancelOccurrence` facade/route (or a `cancel` flag on
`adjust_slot`) that sets `SlotAdjustment.Cancellation{At, By}`, which
`Occurrences()` already honours.

### 4. Birthdays

**What part 1 does.** "Vanya's birthday is Friday" links the contact and
creates a single calendar happening `Vanya's birthday` (kind `event`) on the
resolved date with Vanya as a participant. If the birth year is known
(`birthday.year`), the contact's `dob` is set via `update_contact`; otherwise
the year is a `recommended` question, never blocking.

**Why deferred.** Contactus stores `dob` but Calendarius has no
birthday/anniversary concept and its occurrence expansion handles only
weekly repeats, so a yearly recurring "birthday" happening would not render.
Deriving birthdays from contact DoB into the calendar is a Calendarius +
Contactus integration listed as future work in the Contactius roadmap.

**What part 2 needs.** Either yearly occurrence expansion in Calendarius plus a
`birthday` happening kind derived from `dob`, or a Contactius "upcoming
birthdays" projection the calendar reads. The action protocol's
`before{birthdayOf}` deadline resolution already reads `dob` and part-1
birthday happenings, so it needs no change.

### 5. Contact search and relationship vocabulary

**What part 1 does.** Contact resolution (names, nicknames incl. Russian
diminutives, transliteration, `Mum`/`Dad`/`мама`/`папа` via relationship
edges + gender) runs server-side in `sneat-ai/backend/resolve` over the
space's contact briefs and the caller's own contact record.

**Why deferred.** There is no server-side contact search endpoint and no
profession/provider roles (`dentist`) in `linkage`. Adding a search route or a
role vocabulary is a Contactus/linkage change.

**What part 2 needs.** The `relationship-aware-search` and
`natural-language-query` requirements in
`backstage/spec/features/contactius/ai-capabilities` implemented in Contactus,
so the resolver becomes a thin client of them; provider roles (dentist,
teacher) as linkage roles so "my dentist" resolves to a contact instead of
becoming free text in the appointment title.

### 5b. Listus accepts an empty item ID

`facade4listus.CreateListItems` only generates an item ID when the caller's
ID collides; an empty ID passes through and the list record then fails
validation ("items[0].id missing"). The web client always proposes an ID, so
the bug was invisible. Part 1 works around it in the sneat-go adapter
(proposes a random ID); part 2 should make the facade generate an ID when
none is supplied.

### 6. Listus deep link to a single item

There is no per-item route in Listus (only `/list/:listType/:listID`). Part 1
returns the list page link. Part 2 may add `#item=<id>` handling or an item
route in the Listus frontend.

## Not deferred, explicitly out of MVP scope

Debtus, Bills, Budgetus, Splitus, Assetus and every other extension; web/mobile
chat surfaces; Telegram wiring of the Action Protocol (the existing Telegram
runtime keeps its own typed-action path until part 2 unifies the schema).
