# First run, empty states, help & keyboard

## Studio entry and navigation

`/` opens `/home`. Home offers dashboards, fresh visual analysis, data setup and
[business kits](business-kits.md); creation shortcuts are limited to editor-or-higher
roles. Pinned, favorite and recent sections deduplicate items on Home. The main
navigation has Home, Dashboards and Analyses, with data destinations grouped under
Data. Mobile navigation uses the same groups in its drawer. Collection-specific
dashboard lists retain their own governance sections.

`/widgets/new` starts a fresh visual question unless an explicit `kind` selects SQL,
model or pivot. A fresh question does not restore a previous unfinished analysis.
With no models yet, the source picker opens on tables.

Each subject of the settings is a page with its own address, such as `/settings/team`,
`/settings/sso`, `/settings/api-keys` or `/settings/cache`. A menu beside them has the pages
that the role may open, by group; on a narrow screen it is a list to choose from. The list of
pages is `GROUPS` in `frontend/src/app/pages/settings.tsx`: a new panel is one more line there.
`/settings` resolves to Team for administrators and to Preferences for other members.

## First-run principles

Everything that answers the question a fresh install cannot answer for itself:
*"there is nothing here — what am I supposed to do?"*

Four pieces, each usable on its own:

1. **First-run setup** (`/getting-started`) — a three-step, skippable,
   resumable checklist that gets a brand-new workspace from empty to a real
   dashboard with real numbers.
2. **Empty states that teach** — every list says what the missing object *is*,
   why you would want one, and the one action that fixes it.
3. **Contextual help** — a `?` popover on the handful of concepts the UI alone
   cannot explain.
4. **The keyboard layer** — a complete shortcut map with a `?` cheat sheet.

---

## 1. First-run setup

### What the user sees

Registering creates the account **and** its first organization. Because that
organization is empty, the studio opens on `/getting-started` instead of an
empty dashboard list:

| Step | What it does | Skippable |
|---|---|---|
| 1. Conecte seus dados | Upload a CSV directly, `Conectar um banco` → `/connections/new`, or **Carregar dados de exemplo** in one click | yes |
| 2. Gere seu primeiro dashboard | Choose a model or table explicitly, then generate an editable dashboard from that source | yes |
| 3. Chame o time | Invites, from Settings | optional by design |

"Pular por agora" ends the flow from any step, and the checklist stays
reachable for good under the **help menu (`?` icon in the topbar) → Primeiros
passos**, or with `g` `p`.

The source picker searches models and indexed tables, offers table pagination,
and retains the chosen source while searching. No arbitrary first table is
selected. Loading the sample opens its ready dashboard directly. Uploading a
CSV selects the uploaded table; generating from that table remains an explicit action.

After a CSV upload, a persistent confirmation offers **Criar dashboard com estes
dados**, **Explorar estes dados**, and **Fazer isso depois**. A generation failure
keeps the uploaded data and offers retry without another upload. The upload API
refreshes the schema and browse index through the audited introspection path
before returning, so the table can be used immediately. Connection, browse and
onboarding queries refresh after upload.

### Personal onboarding intent

The optional choice **Acompanhar meu negócio** / **Entregar no meu sistema**
adapts the suggested next action. Business users are directed to the existing
sales, receivables and operations kits. Product integrators are directed to the
integration assistant in `/settings/embed`, which supports customer-filter
review and a downloadable portal example. Both paths retain the CSV, database
and fictional example options; neither creates content simply by being selected.

`POST /api/v1/onboarding/intent` accepts `business`, `embed` or `null` under the
`intent` key. The nullable preference belongs to the authenticated member in the
active organization and is returned in every onboarding snapshot. It survives
reload and replaying the tour; **Decidir depois** clears it. Existing installations
start with no preference after migration `2026_09_09_180000`.

Viewers may save a preference, but it grants no role, resource access or completion
credit. Editor-only suggestion links are hidden from viewers, who instead see an
access explanation. Existing destination authorization remains in force. Failed
saves restore the previous selection and offer another attempt. The initial
start response settles before choices are enabled, preventing it from overwriting
a newer preference in the client cache.

### Starting an analysis

The analysis chooser starts with **Visual, sem SQL**, which opens a fresh
`/explore?new=1` question without requiring a prebuilt model. The source picker
offers tables by default when no models exist. Explicit SQL, model and pivot
entry points remain available; an unqualified `/widgets/new` link opens visual
exploration. A fresh creation action does not restore the previous session's
question; ordinary exploration and shared question links still restore normally.

### The sample data is a real database

The in-app **Carregar dados de exemplo** button installs a small-business dashboard
and opens it immediately. It creates an ordinary read-only SQLite connection,
two editable semantic models and six analyses, then publishes the dashboard for
workspace readers. It does not create a public link or send any notifications.

The example uses **fictional BRL data from June–August 2026** and an explicit
receivables snapshot on **2026-09-01**. It deliberately keeps fixed dates so that
results remain reproducible; the labels never claim this is the current month.

| Analysis | Definition / expected result |
|---|---|
| August sales | 10 paid orders, BRL 5,060 total, BRL 506 average order |
| Sales trend | Paid orders from June to August; BRL 14,130 over the three months |
| August goal | BRL 5,060 of an illustrative BRL 6,000 target |
| Overdue receivables | 3 invoices, BRL 1,350 remaining balance, BRL 450 average |
| Sales by seller | August paid sales grouped by seller |
| Overdue balance by customer | Positive balances due **before** 2026-09-01, grouped by customer |

Sales count one row per order and exclude pending/cancelled orders. Sales are
before costs and taxes, not profit. Receivables use remaining balances after
partial payments; zero/negative balances and invoices due on/after the snapshot
are excluded. Titles, metric labels and explanations are saved in Portuguese,
English, Spanish or French according to the installing person's UI language. Reopening
in another language preserves the original saved content and user edits.

New installations include **About this analysis** definitions on all six cards.
These are generated after the sample's final filters and goal are applied: the
August sales cutoff, the inclusive August goal period and illustrative target,
and the positive overdue balance cutoff are stated on the relevant cards. The
source label explicitly identifies the fictional business data. Reopening an
existing installation leaves its notes and published version unchanged.

Package `samples` of the Go server builds the sample through the same business-kit
planner, model/widget writers, query engine and publisher used by ordinary authoring.
The rows are in `backend/samples/orders.csv` (the same 36 orders as
`examples/sales-dashboard/sales.csv`) and `receivables.csv`. Each organization has its
own SQLite file, `samples/org_<ulid>.sqlite`, in the folder that also has `uploads/`:
`MD_SQLITE_ROOT`, or the storage folder of the server when no root is configured.

The organization records exact sample identities under `settings.business_sample`.
A repeat call returns the existing objects with `created: false`: it does not
restore renamed content, rewrite models or publish pending edits. The button then
says **Abrir o painel de exemplo**. Another organization's IDs and coincidentally
matching names cannot take over an installation. If a root object is deleted,
a later load creates a fresh example without deleting the remaining user content.
Creation is transactional under an organization row lock; failures remove the new
SQLite file and roll back the application objects. Current resource access and
SQLite policy apply to reopening. Creating a connection in a workspace governed
by row security requires an administrator, just like ordinary connection creation.

The UI sends `POST /api/v1/onboarding/sample-data` with
`{"locale":"pt-BR"}`. Locale accepts `pt-BR`, `en` or `es`, and is the language of the
person when it is not sent. This is the only example that the server makes. The Sales
Demo dashboard of the browser tests comes from the seeder `demo` (`backend/app.sh db:seed demo`).

This is an authenticated workspace example. It is **not** an anonymous hosted
sandbox with automatic expiration/reset. Replaying the onboarding checklist
resets personal progress only; it does not erase sample objects or user changes.

### How "never nag twice" works

Progress lives in `onboarding_states`, one row per **(organization, user)**:

| column | meaning |
|---|---|
| `steps` | `{step: ISO-8601}` — when each step was recorded |
| `started_at` | the flow was opened once. **This is the only thing the auto-redirect reads** |
| `skipped_at` | "pular por agora" |
| `completed_at` | every required step (`connect`, `dashboard`) is done |
| `sample_data_at` | the one-click sample was loaded |

Per organization because the checklist is about the *workspace*; per user
because the *prompt* is about a person — a colleague joining an established
organization has never seen the flow, while the founder must never be asked
twice.

`GET /onboarding` also returns **live facts** (`hasDataSource`, `hasModel`,
`hasDashboard`, `hasPublishedDashboard`, `sampleData`, `sampleDashboard`,
`sampleModel`, `memberCount`). A step whose outcome already exists reads as
done even if nobody clicked it, which is what makes the flow *resumable*:
connect a database by hand, come back, and step 1 is already ticked instead of
disagreeing with your own studio.

`shouldPrompt` — the flag the client's `FirstRunGate` redirects on — is true
only when the flow was never opened, never skipped, is not complete **and**
the workspace has no dashboards at all. An organization that already has
content never greets a new member with a wizard, and the gate only ever fires
on the landing route (`/` or `/dashboards`), so a shared deep link is never
hijacked.

### API

```
GET    /api/v1/onboarding                the snapshot (does not silence the prompt)
POST   /api/v1/onboarding/intent         what the member came for, or null
POST   /api/v1/onboarding/start          "I opened the flow" — silences the prompt
POST   /api/v1/onboarding/steps/{step}   mark one step done (idempotent)
POST   /api/v1/onboarding/skip           "pular por agora"
POST   /api/v1/onboarding/reset          replay the flow
POST   /api/v1/onboarding/sample-data    load the example (editor+)
```

Reading and personal progress are viewer-safe — a viewer who cannot create
content still benefits from being told what the studio is. Loading the sample
writes real objects, so it carries the ordinary `org.role:editor` gate.

Marking a step twice keeps the **first** timestamp: "when did this workspace
get its first dashboard" is a fact about the workspace, not about the last
click.

---

## 2. Empty states

Every list page answers three questions instead of one:

- **what** the missing object is (title + description),
- **why** anyone would want one (`hint`, one plain sentence),
- **how** to get one (primary action), plus a cheaper alternative
  (`secondaryAction` — usually **Ver exemplo**).

"Ver exemplo" is offered **only when the sample object genuinely exists**
(`facts.sampleDashboard` / `facts.sampleModel`). A link to a demo nobody
installed is worse than no link; without one, the dashboards list points at
`/getting-started` instead.

Three empties are deliberately kept apart, because they mean different things
and need different answers:

| situation | what it says | the way out |
|---|---|---|
| nothing exists yet | what the object is, and why | create it |
| a search matched nothing | *Nada encontrado para "x"* | **Limpar busca** |
| a filter matched nothing (trash) | the filter, not the trash, is empty | **Limpar filtros** |

### A widget with zero rows

A blank chart cannot tell you whether the query has no data or your filters
removed it, so the cell says which:

- **Sem dados** — the query ran and returned nothing.
- **Nenhuma linha com os filtros atuais** — plus a **Limpar filtros** button.

The distinction is drawn from what the render payload **already** carries:
`meta.rowCount === 0`, combined with `activeFilterKeysForWidget()` — the
filters the *reader* applied (a value they chose, or a drill-down click),
never the document's own defaults, which are part of what the card means. A
`field` binding counts (it narrows server-side just as much); a card bound to
`ignore` does not. No new server signal was invented for this.

---

## 3. Contextual help

A `?` button next to the concepts the UI genuinely cannot explain by itself:

| concept | where it lives |
|---|---|
| Modelo ou widget? | the `/models` and `/widgets` page headers |
| Rascunho ou publicado? | the publish affordances |
| Como o filtro global chega em cada card | the global-filters modal |
| Parâmetros travados no embed | the embed modal |
| De onde vem a política de cache | Settings › cache |
| Cardinalidade e contagem inflada | the join editor |

They are **popovers, not a tour**: no library, no step counter, no modal that
traps you. Escape and a click outside close them, and nothing on the page is
blocked while one is open.

Each links to its `docs/` page when `VITE_DOCS_URL` is set (a base URL, no
trailing slash). Unset — the default — the popover prints the file path
instead, so a fork never ships a dead link.

---

## 4. Keyboard

`?` opens the cheat sheet from any screen. It renders the same registry the
dispatcher reads, so a binding cannot exist without being documented.

| | |
|---|---|
| `g` `d` / `w` / `m` / `c` | dashboards · widgets · models · connections |
| `g` `e` / `b` / `l` / `t` / `s` / `p` | explorar · explorar dados · linhagem · lixeira · configurações · primeiros passos |
| `c` | create on the current screen |
| `⌘S` / `Ctrl+S` | save (dashboard editor, all three widget builders) |
| `⌘⇧P` | publish |
| `⌘E` | toggle draft ⇄ published |
| `⌘K` | search everything (the command palette) |
| `?` | this list |
| `Esc` | close whatever is open |

Two rules make it safe to live with:

- **Bare letters never fire while you are typing.** Inputs, textareas,
  selects, `contenteditable` regions and the whole `.monaco-editor` subtree
  belong to the user. (Monaco's real focus target is a hidden textarea, but a
  click on the minimap lands on a plain div — hence the subtree, not the tag.)
- **Modifier combos keep working everywhere**, because `⌘S` inside a SQL pane
  is exactly where you want it — and it beats the browser's own save dialog.

A shortcut bound to an action **no screen claimed does nothing at all** — no
navigation, no swallowed browser binding. The cheat sheet labels those
"depende da tela", and "vale nesta tela" when the current screen has claimed
one, so `⌘S` doing nothing is explained rather than mysterious.

Shortcuts are also spelled out where they are used: the help menu shows `?`
next to *Atalhos do teclado* and `⌘K` next to *Buscar em tudo*.
