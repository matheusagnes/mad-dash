// Copy-paste host snippet for the iframe embed (EmbedModal). Mirrors the
// handshake in shared/bridge/protocol.ts: the iframe broadcasts embed:ready,
// the host answers host:init {session} and applies embed:resize. The token
// rides ONLY in the postMessage session — never in the iframe URL.
import { PROTOCOL_VERSION } from '@/shared/bridge/protocol';

export interface EmbedSnippetInput {
  /** Origin serving embed.html (VITE_EMBED_ORIGIN or the studio origin). */
  embedOrigin: string;
  /** API origin the embed talks to (…/api/embed/v1 is appended). */
  apiBase: string;
  dashboardUlid: string;
  /** The freshly minted embed JWT (scoped, short-lived — NOT a PAT). */
  token: string;
  /** Seconds until the token expires. */
  expiresIn: number;
}

export function embedSnippet(input: EmbedSnippetInput): string {
  const { embedOrigin, apiBase, dashboardUlid, token, expiresIn } = input;
  return `<!-- mad-dash embed · dashboard ${dashboardUlid} -->
<iframe id="mad-dash-embed" src="${embedOrigin}/embed.html"
        style="width:100%;min-height:480px;border:0;" title="mad-dash"></iframe>
<script>
(function () {
  var iframe = document.getElementById('mad-dash-embed');
  // SECURITY: mint this token on YOUR server (POST ${apiBase}/api/v1/dashboards/${dashboardUlid}/embed-token
  // using your API credentials) and inject it into the page — never expose a
  // personal access token to the browser. Refresh it before ttl runs out by
  // posting {v:${PROTOCOL_VERSION}, type:'host:token', token:'…'} to the iframe.
  var session = {
    apiBase: '${apiBase}/api/embed/v1',
    dashboardUlid: '${dashboardUlid}',
    token: '${token}',
    ttl: ${expiresIn}
  };
  window.addEventListener('message', function (event) {
    if (event.origin !== '${embedOrigin}') return;
    var msg = event.data || {};
    if (msg.v !== ${PROTOCOL_VERSION}) return;
    if (msg.type === 'embed:ready') {
      iframe.contentWindow.postMessage(
        { v: ${PROTOCOL_VERSION}, type: 'host:init', session: session },
        '${embedOrigin}'
      );
    }
    if (msg.type === 'embed:resize' && msg.height) {
      iframe.style.height = msg.height + 'px';
    }
  });
})();
</script>`;
}
