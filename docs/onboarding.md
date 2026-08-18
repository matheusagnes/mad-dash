# First run, empty states, help & keyboard

Everything that answers the question a fresh install cannot answer for itself:
*"there is nothing here — what am I supposed to do?"*

Four pieces, each usable on its own:

1. **First-run setup** (`/primeiros-passos`) — a three-step, skippable,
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
organization is empty, the studio opens on `/primeiros-passos` instead of an
empty dashboard list:

| Step | What it does | Skippable |
|---|---|---|
| 1. Conecte seus dados | `Conectar um banco` → `/connections/new`, or **Carregar dados de exemplo** in one click | yes |
| 2. Gere seu primeiro dashboard | Runs **X-ray** over the first model (or the first indexed table) and lands on the finished dashboard | yes |
| 3. Chame o time | Invites, from Settings | optional by design |

"Pular por agora" ends the flow from any step, and the checklist stays
reachable for good under the **help menu (`?` icon in the topbar) → Primeiros
passos**, or with `g` `p`.

### The sample data is a real database

`Carregar dados de exemplo` calls
`App\Services\Onboarding\SampleDataInstaller`, which writes a genuine SQLite
file (`storage/app/demo/sales.sqlite`: 60 customers, 900 orders over 12
months) and registers it as an ordinary **read-only data source**. Everything
downstream — introspection, the semantic layer, X-ray, the query cache,
publishing, embedding — behaves exactly as it will against a warehouse.
Nothing about it is a demo mode.

The same service is the body of `DemoSeeder`, so
`php artisan db:seed --class=DemoSeeder` and the in-app button can never drift
apart. Both are idempotent: every write is a `firstOrCreate` on an org-scoped
natural key, so pressing the button twice re-uses the existing objects and
answers with the same ulids (`created: false`).

An instance that forbids SQLite (`mad-dash.security.allow_sqlite=false`) or
pins `sqlite_root` refuses the sample with the ordinary `datasource.invalid`
envelope — the same guard a hand-made connection goes through.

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
GET    /api/v1/onboarding                the snapshot (never mutates)
POST   /api/v1/onboarding/start          "I opened the flow" — silences the prompt
POST   /api/v1/onboarding/steps/{step}   mark one step done (idempotent)
POST   /api/v1/onboarding/skip           "pular por agora"
POST   /api/v1/onboarding/reset          replay the flow
POST   /api/v1/onboarding/sample-data    load the sample warehouse (editor+)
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
`/primeiros-passos` instead.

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
