/** What EmbedModal gives to paste in a page: the script and the tag of src/element/mad-dash.ts. */
export type EmbedSnippetInput = {
  /** Where /embed.js is. */
  embedOrigin: string;
  /** Where the server of the site asks for tokens. */
  apiOrigin: string;
  token: string;
} & ({ dashboard: string; widget: string | null } | { timeline: string });

/** The two addresses of this installation. */
export function whereEmbedsAre(): { embedOrigin: string; apiOrigin: string } {
  const embedOrigin = import.meta.env.VITE_EMBED_ORIGIN ?? window.location.origin;
  return { embedOrigin, apiOrigin: import.meta.env.VITE_API_URL || embedOrigin };
}

export function embedSnippet(about: EmbedSnippetInput): string {
  const { embedOrigin, apiOrigin, token } = about;
  const isTimeline = 'timeline' in about;
  const attributes = [
    isTimeline ? `timeline="${about.timeline}"` : `dashboard="${about.dashboard}"`,
    ...(isTimeline || about.widget === null ? [] : [`widget="${about.widget}"`]),
    `token="${token}"`,
  ];
  const minted = isTimeline
    ? `timelines/${about.timeline}/embed/token`
    : `dashboards/${about.dashboard}/embed-token`;
  return `<script src="${embedOrigin}/embed.js" async></script>
<!--
  This token ends. In production, take token="..." away and write
  token-url="/an/address/of/yours": your server asks
  POST ${apiOrigin}/api/v1/${minted}
  with its API key, which never goes to the browser, and answers what it got.
-->
<mad-dash
  ${attributes.join('\n  ')}
></mad-dash>`;
}
