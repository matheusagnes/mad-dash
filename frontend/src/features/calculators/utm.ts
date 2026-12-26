/** Links that tell the analytics where a visit came from. */
export const UTM_FIELDS = ['source', 'medium', 'campaign', 'term', 'content'] as const;
export type UtmField = (typeof UTM_FIELDS)[number];
export type Utm = Record<UtmField, string>;

/** The ones that every campaign has. */
export const REQUIRED: readonly UtmField[] = ['source', 'medium', 'campaign'];

/** What the ad platforms fill in: {{campaign.name}} or {keyword}. It goes as it was written. */
const FILLED_LATER = /(\{\{[^{}]+\}\}|\{[^{}]+\})/;
const besides = (text: string, change: (part: string) => string) =>
  text
    .split(FILLED_LATER)
    .map((part) => (FILLED_LATER.test(part) ? part : change(part)))
    .join('');

/** The same campaign with other letters is another campaign for the analytics. */
export const tidy = (text: string) =>
  besides(text.trim(), (part) =>
    part.normalize('NFD').replace(/\p{M}/gu, '').toLowerCase().replace(/\s+/g, '-'),
  );

/** The address with the marks, or null when it is not one of a site. What it already had stays. */
export function marked(address: string, utm: Utm): string | null {
  const written = address.trim();
  let url: URL;
  try {
    url = new URL(/^[a-z][a-z\d+.-]*:/i.test(written) ? written : `https://${written}`);
  } catch {
    return null;
  }
  if (!/^https?:$/.test(url.protocol) || !url.hostname.includes('.')) return null;
  const kept = url.search
    .slice(1)
    .split('&')
    .filter(
      (pair) => pair !== '' && !/^utm_(source|medium|campaign|term|content)(=|$)/i.test(pair),
    );
  const marks = UTM_FIELDS.filter((field) => utm[field] !== '').map(
    (field) => `utm_${field}=${besides(utm[field], encodeURIComponent)}`,
  );
  const query = [...kept, ...marks].join('&');
  return `${url.origin}${url.pathname}${query === '' ? '' : `?${query}`}${url.hash}`;
}
