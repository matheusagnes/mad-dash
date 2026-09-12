# Accessibility: implementation and audit coverage

Audit date: September 9, 2026. This is an incremental implementation record, not
a conformance statement or a comparative usability result.

## Keyboard navigation and reading

Studio's first tab stop is **Skip to content** (localized in Portuguese, English
and Spanish). Activating it focuses the main region and resets that region's
scroll position without changing the route or its query parameters. The link is
visible on focus, including on a 390 px viewport. Normal tab order then continues
inside the page. Authentication pages have a main landmark and a primary heading;
the visual-analysis source picker also uses a primary heading.

The document language follows the selected Studio locale, including changes made
without reloading. This supplies the language used by assistive speech tools; it
does not by itself verify how a specific screen reader pronounces every label.

Guided questions now restore focus to the exact button that opened the dialog
after Escape or Cancel, including the compact entry. Applying a first question
replaces its original button; in that case focus returns to the main region so
the next Tab stays within the analysis. The browser audit found that these
buttons sit outside Radix's trigger and needed explicit focus restoration.

Ordinary and pivot result tables expose named, focusable scroll regions. Arrow
keys use browser scrolling, with a visible focus outline. Titles name the regions;
untitled tables get a localized fallback. The shared rendering change also applies
to embeds and public pages. Pivot and dashboard editing alternatives to dragging
are described in [analysis editing](analysis-editor.md).

## Focus after page navigation

Studio now focuses its main region after a pathname change, including browser
back navigation. It waits for closing dialogs and menus to unmount so their focus
traps and return-to-trigger behavior do not override the destination. The initial
page keeps its normal tab order and skip link. Query-only updates (such as filters)
do not move focus. A destination's autofocus is preserved; new keyboard or pointer
input cancels a pending transfer. Closing the mobile navigation with Escape
returns focus to the button that opened it.

The production-build journey verifies the main navigation, subsequent Tab inside
content, browser Back, mobile Escape, the collapsed Data menu and Help → Getting
started. It runs at 1440, 390 and 320 CSS pixels against the isolated sample API.
The review also found analysis-library cards overflowing on phones. Their titles
now wrap, metadata and actions can occupy separate lines, and the loaded library
fits the main container at those widths. See the
[verification report](verification/navigation-focus-2026-09-09.json).

This is focus and layout evidence for these paths, not a screen-reader audit.
Query changes that replace an entire subview, destination announcements during
asynchronous loading, remaining overlays and dashboard/embed/public redraws still
need their own review.

## Data actions and form descriptions

Ordinary result rows expose a native button in the first visible cell when a
handler is supplied. A URL/email in that cell keeps its independent link, with a
separate inspect button. Grouped rows retain their original record index. Pivot
values and subtotals expose native buttons with row/column/measure context; ordinary
totals remain plain cells, and nullable intersections retain their null payload.
Enter and Space invoke the existing configured filter/navigation handler once.
Tables without handlers have no artificial actions. In Studio dashboard editing or
when no drill metadata exists, table/pivot click handlers are omitted.

Explore moves focus to its inline actions when a result is selected. Escape or
Cancel returns focus to the source; choosing Filter or See detail focuses the result
area. An in-flight refresh does not pull focus back from an action the person has
already reached. Dashboard/public/embed redraw focus still needs the wider audit.

Form controls associate only the descriptions/messages actually mounted in their
FormItem. Optional instructions, custom IDs, errors and external help references
are combined and updated as they appear/disappear. Validation messages have an alert
role while errors exist. Login's clean and invalid states now scan without missing
description references in either theme.

The real Explore journey also exposed and fixed a request-lifecycle issue:
StrictMode effect replay disposed the runner created during rendering, leaving
subsequent requests stuck. Each effect setup now owns a fresh runner; cleanup cancels
only that runner. Tests exercise effect replay, cancellation and late old responses.

## Default result colors

The light theme's success, warning and error text is darker, and secondary result
text is darker in light mode/lighter in dark mode. This improves chart labels,
small result text and status badges. Studio, embed and public-page defaults use the
same revised semantic values. The profile initial uses ordinary foreground text
on its tinted circle so it remains readable in dark mode. Validation labels/messages
also revealed insufficient destructive-text contrast in dark mode. The revised error
colors cover ordinary text, destructive-button text and hover backgrounds in both themes.

The contrast regression reads the shipped Studio/embed CSS tokens. It checks text
and 12%/14% tinted status badges against both default surfaces in light and dark
modes, requiring at least 4.5:1 for the small text. It does not certify arbitrary
host accents, per-card custom colors, opacity overrides, chart category palettes,
all control states or every possible background.

The measurement uses the W3C definition of relative luminance and
[minimum text contrast](https://www.w3.org/WAI/WCAG22/Understanding/contrast-minimum).
The skip link addresses repeated navigation as described in
[bypass blocks](https://www.w3.org/WAI/WCAG22/Understanding/bypass-blocks).

## Current automated coverage

`frontend/e2e/accessibility.spec.ts` runs axe in the actual browser, with WCAG
2.0/2.1 A and AA, 2.2 AA and best-practice tags. No rule exclusions are used.

| Surface / behavior | Evidence |
|---|---|
| Login, Home, seeded Sales Demo, new visual-analysis source picker, Team settings | Twelve scans: five rendered pages plus invalid login in both themes |
| Skip link | First tab stop, visible focused link, Enter moves focus to main, next Tab stays inside content; desktop and 390 px |
| Table / pivot scrolling | Named focusable regions, actual Arrow-key scroll movement and visible outline |
| Language | English document language at boot; Portuguese after changing language in the interface |
| Result text / tinted badges | Four CSS-based contrast cases covering Studio/embed and both themes |
| Table / pivot data actions | Keyboard filtering of a real published dashboard; grouped/subtotal/null payload and independent-link component tests |
| Explore detail | Real preview returns multiple source records restricted to the selected country; action focus, Escape and cancellation verified |
| Form associations | Optional/custom/external descriptions, focused errors and recovery; invalid login in both themes |
| Existing editor operations | Separate pivot and dashboard geometry keyboard/persistence journeys |

Scans save screenshots plus JSON containing both `violations` and `incomplete`.
An empty violations list does **not** mean an incomplete finding passed. Browser
scans cover these rendered states; they do not infer coverage of unopened menus,
validation errors, administrative forms, every analysis type or assistive software.

## Reflow and reduced motion

The September 9 continuation checks Home, onboarding, business kits, table
exploration, Team settings, a business dashboard and an analysis reader at
**640×512 and 320×256 CSS pixels**. These are the layout viewports equivalent to
200% and 400% zoom from 1280×1024. The check measures the main scrolling container
as well as header controls, since a fixed-height app shell can hide overflow from
document-level checks. This is viewport-based reflow evidence, not automation of
the browser's native zoom control or a text-only enlargement test.

The [W3C reflow explanation](https://www.w3.org/WAI/WCAG22/Understanding/reflow.html)
uses an equivalent 320 CSS-pixel width for vertically scrolling content. Tables
and charts can need their own two-dimensional layout; that exception does not
extend to surrounding instructions and controls. Native zoom and text resizing
remain separate checks under [resize text](https://www.w3.org/WAI/WCAG22/Understanding/resize-text.html).

Studio, embedded dashboards and public readers now share a reduced-motion CSS
rule for transitions, animated loading cues and smooth scrolling. Near-zero CSS
animation duration keeps completion events available to components that need
them to unmount. Loading state and labels remain available. ECharts separately
disables initial/update animation and tooltip movement when the browser reports
`prefers-reduced-motion: reduce`, including live preference changes and subsequent
data or theme updates. Returning to the normal preference restores the chart's
ordinary options. No chart instance is replaced just to change the preference.

The keyboard journey at 320×256 uses Tab, Space, native-select type-ahead, Enter
and Escape to configure and apply a monthly question. The headless macOS Chromium
popup did not respond to arrow-key option navigation even in a plain HTML
reproduction, so this test makes no claim about that native popup behavior.
Shared chart tests verify motion options and listener disposal; compiled embed and
public journeys change the preference while a real render request is pending,
then release it and verify that results are still drawn.

## Open findings and next checks

- Home card text and SVG chart labels produce incomplete contrast findings because
  axe cannot resolve some overlapping/image backgrounds. Screenshots were reviewed,
  and default semantic token pairs were measured; this is not blanket clearance of
  every such node or chart configuration.
- Broaden the page-change coverage above and audit dashboard/public/embed redraw focus, remaining form errors, disabled/hover/focus states,
  assistant overlays, narrow-screen keyboard navigation and remaining editors.
- Verify native 200%/400% browser zoom and 200% text-only resizing beyond the
  equivalent viewport checks above; audit forced colors, complete text alternatives
  for chart interactions and an actual screen reader/browser combination. Check
  third-party surfaces beyond the shared motion controls covered here.
- Perform observed tasks with people using keyboard and assistive technology.
  Automated tests and screenshots cannot replace that validation.

The accessibility workstream and the full product goal remain open. Track subsequent
fixes and acceptance evidence in the [delivery tracker](product-execution.md).


The embed/public card renderers now omit drill handlers when no emitted key has an
adjustable filter destination. Their table/pivot cells consequently omit keyboard
action buttons in read-only scopes. Component tests and the live token-renewal
journey verify removal and restoration of these controls. This checks destination
availability; null/missing values on individual drill hits still need finer review.

## Studio fullscreen reading

The expanded analysis uses a modal focus scope and named tab/panel relationships.
It initially focuses Close. Arrow keys switch between Visualization and Data;
Data has a table caption, scoped column headers and a named focusable scroll region.
The header wraps on narrow screens and exposes exports through a labeled menu.
Escape respects menu and nested-alert layers. Closing returns to the invoking
control or the card's available action when a touch menu has already unmounted.
The standalone reader coverage is recorded below; broader chart-interaction and assistive-technology checks remain open.

## Standalone expanded readers

Embed and public-link readers now use shared, theme-aware modal and tab primitives
without importing Studio styles. Close receives initial focus, arrows switch tabs,
and the Data table has a caption, scoped headers and a named scroll region.
The header wraps on a phone. Closing focuses the invoking control, including when
that requires scrolling within an embedded host. The embed's downloads use a named
menu; a public expanded reader retains its existing absence of those actions.

Six component cases cover both channels' keyboard behavior, focus return, loading,
failed Data-state withholding and recovery. Actual iframe and anonymous-page browser
journeys exercise those flows at 390 px, with a real CSV download from the embed,
a real public-link revocation, and a simulated expired-session API response in the
embed. The expanded view unmounts in both terminal states. The public Data-state axe
scan has zero violations and zero incomplete findings, with no rule exclusions.
This is a scoped rendered-state check, not an audit of all charts or host themes.
