/** What EmbedModal gives to paste in a page: the script and the tag of src/element/mad-dash.ts. */
export interface EmbedSnippetInput {
  /** The origin that serves embed.html and embed.js. */
  embedOrigin: string;
  apiOrigin: string;
  dashboard: string;
  /** The only card to show, or null for the whole dashboard. */
  widget: string | null;
  /** One that was just made, to try it with. It ends. */
  token: string;
}

export function embedSnippet({
  embedOrigin,
  apiOrigin,
  dashboard,
  widget,
  token,
}: EmbedSnippetInput): string {
  const attributes = [
    `dashboard="${dashboard}"`,
    ...(widget === null ? [] : [`widget="${widget}"`]),
    ...(apiOrigin === embedOrigin ? [] : [`api-base="${apiOrigin}/api/embed/v1"`]),
    `token="${token}"`,
  ];
  return `<script src="${embedOrigin}/embed.js" async></script>
<!--
  This token ends. In production, take token="..." away and write
  token-url="/an/address/of/yours": your server asks
  POST ${apiOrigin}/api/v1/dashboards/${dashboard}/embed-token
  with its API key, which never goes to the browser, and answers what it got.
-->
<mad-dash
  ${attributes.join('\n  ')}
></mad-dash>`;
}
