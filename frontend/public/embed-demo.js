// The embed is served from THIS origin in dev (Vite multi-page build).
// In production this constant is the mad-dash origin the iframe points at.
const EMBED_ORIGIN = window.location.origin;
const V = 1; // bridge protocol version (Envelope v1)

const cfg = document.getElementById('cfg');
const logEl = document.getElementById('log');
const mount = document.getElementById('mount');
let frame = null;
let refreshTimer = 0;

const log = (dir, msg) => {
  logEl.textContent += `${dir} ${JSON.stringify(msg)}\n`;
  logEl.scrollTop = logEl.scrollHeight;
};

// Pre-fill from the query (?dash=&token=&api=) — dev convenience only.
const q = new URLSearchParams(location.search);
for (const k of ['api', 'dash', 'token']) if (q.get(k)) cfg.elements[k].value = q.get(k);

/**
 * PLACEHOLDER token minting. A real host implements this as a call to
 * ITS OWN backend, which holds a mad-dash PAT and calls
 * POST /api/v1/dashboards/{ulid}/embed-token, then returns {token, ttl}
 * to the browser. Here (dev fixture) it resolves the manually pasted
 * token so the refresh path can be exercised end-to-end.
 */
async function fetchToken() {
  // e.g. return (await fetch('/my-backend/embed-token?dash=…')).json();
  return { token: cfg.elements.token.value.trim(), ttl: Number(cfg.elements.ttl.value) || 900 };
}

const themeOf = () => {
  const t = {};
  if (cfg.elements.mode.value) t.mode = cfg.elements.mode.value;
  if (cfg.elements.accent.value) t.accent = cfg.elements.accent.value;
  return t;
};

const post = (msg) => {
  if (!frame) return;
  // Outbound is ALWAYS origin-pinned — never '*'.
  frame.contentWindow.postMessage({ v: V, ...msg }, EMBED_ORIGIN);
  log('→', msg.type);
};

function scheduleRefresh(ttl) {
  clearTimeout(refreshTimer);
  // Refresh ttl-60s before expiry (floor 5s for tiny dev ttls).
  const inMs = Math.max((ttl - 60) * 1000, 5000);
  refreshTimer = setTimeout(async () => {
    const { token, ttl: nextTtl } = await fetchToken();
    post({ type: 'host:token', token, ttl: nextTtl });
    scheduleRefresh(nextTtl);
  }, inMs);
  log('·', `host:token scheduled in ${Math.round(inMs / 1000)}s`);
}

window.addEventListener('message', async (e) => {
  // Origin lock + source lock: only OUR iframe, only the embed origin.
  if (e.origin !== EMBED_ORIGIN || !frame || e.source !== frame.contentWindow) return;
  const msg = e.data;
  if (!msg || msg.v !== V || typeof msg.type !== 'string') return;
  log('←', { type: msg.type, ...(msg.type === 'embed:resize' ? { height: msg.height } : {}) });

  switch (msg.type) {
    case 'embed:ready': {
      const { token, ttl } = await fetchToken();
      post({
        type: 'host:init',
        session: {
          apiBase: cfg.elements.api.value.trim(),
          dashboardUlid: cfg.elements.dash.value.trim(),
          token,
          ttl,
        },
        theme: themeOf(),
        locale: cfg.elements.locale.value,
      });
      scheduleRefresh(ttl);
      break;
    }
    case 'embed:resize':
      frame.style.height = `${Math.max(msg.height, 160)}px`;
      break;
    case 'embed:error':
      log('!', { code: msg.code, message: msg.message });
      break;
    case 'embed:filter':
      log('·', { filters: msg.filters });
      break;
    case 'embed:navigate':
      // Cross-dashboard drill is delegated to the host: mint a token for
      // the target dashboard and swap the iframe (not done in this demo).
      log('·', { navigate: msg.target });
      break;
  }
});

cfg.addEventListener('submit', (e) => {
  e.preventDefault();
  clearTimeout(refreshTimer);
  mount.innerHTML = '';
  frame = document.createElement('iframe');
  // No token, no session, nothing sensitive in the URL — ever.
  frame.src = '/embed.html';
  frame.title = 'mad-dash dashboard';
  mount.appendChild(frame);
  log('·', 'iframe mounted, waiting for embed:ready');
});

document.getElementById('retheme').addEventListener('click', () => {
  post({ type: 'host:theme', theme: themeOf() });
});
document.getElementById('refresh').addEventListener('click', async () => {
  const { token, ttl } = await fetchToken();
  post({ type: 'host:token', token, ttl });
});
