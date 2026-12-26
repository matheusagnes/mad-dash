/**
 * @mad-dash/react — React SDK for embedding mad-dash dashboards.
 *
 * Dependency-free (React is a peer). The whole public surface is one
 * component plus one token helper; everything else is types describing the
 * postMessage contract documented in `docs/embedding.md`.
 */
export { MadDashDashboard } from './MadDashDashboard';
export type { MadDashDashboardProps, MadDashError } from './MadDashDashboard';

export { useMadDashToken } from './useMadDashToken';
export type { UseMadDashTokenOptions } from './useMadDashToken';

export {
  normalizeToken,
  readJwtExp,
  refreshDelayMs,
  resolveTtl,
  DEFAULT_TTL_SECONDS,
  REFRESH_AT_FRACTION,
} from './token';
export type {
  MadDashTokenContext,
  MadDashTokenProvider,
  MadDashTokenResult,
  ResolvedToken,
} from './token';

export { PROTOCOL_VERSION, TOKEN_EXPIRED_CODE, parseInbound } from './protocol';
export type {
  EmbedError,
  EmbedFilter,
  EmbedLoaded,
  EmbedNavigate,
  EmbedReady,
  EmbedResize,
  HostFilters,
  HostInit,
  HostSession,
  HostTheme,
  HostToken,
  InboundMessage,
  MadDashFilters,
  MadDashTheme,
  OutboundMessage,
} from './protocol';
