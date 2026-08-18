/**
 * The concepts a first-time user genuinely cannot guess.
 *
 * The bar for being here is deliberately high: a "?" next to something
 * self-evident is noise, and noise is what makes people stop reading the ones
 * that matter. Each entry names ONE distinction the product makes that the
 * UI alone does not explain, and points at the `docs/` page that goes deeper.
 *
 * Copy lives in i18n (`help:concepts.<id>.{title,body}`); this module only
 * says which concepts exist and where they are documented.
 */
export const HELP_CONCEPTS = [
  'modelVsWidget',
  'draftVsPublished',
  'filterBinding',
  'embedLockedParams',
  'cacheInheritance',
  'fanoutCardinality',
] as const;

export type HelpConceptId = (typeof HELP_CONCEPTS)[number];

/** Repository-relative doc page backing each concept. */
export const CONCEPT_DOC: Record<HelpConceptId, string> = {
  modelVsWidget: 'semantic-layer.md',
  draftVsPublished: 'embedding.md',
  filterBinding: 'semantic-layer.md',
  embedLockedParams: 'embedding.md',
  cacheInheritance: 'self-hosting.md',
  fanoutCardinality: 'semantic-layer.md',
};

/**
 * Where the docs live for THIS install.
 *
 * Empty by default and that is deliberate: a self-hosted copy has the `docs/`
 * folder next to it, and shipping a hard-coded GitHub link that 404s for a
 * fork would be worse than showing the file path. Set `VITE_DOCS_URL` to a
 * base URL (no trailing slash) to turn the hints into real links.
 */
const DOCS_BASE = (import.meta.env.VITE_DOCS_URL ?? '').replace(/\/+$/, '');

/** An absolute doc URL, or null when this install has no docs base configured. */
export function docHref(concept: HelpConceptId): string | null {
  return DOCS_BASE === '' ? null : `${DOCS_BASE}/${CONCEPT_DOC[concept]}`;
}

/** The path to show when there is no link to give — still actionable. */
export function docPath(concept: HelpConceptId): string {
  return `docs/${CONCEPT_DOC[concept]}`;
}
