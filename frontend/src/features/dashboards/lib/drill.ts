// Studio-side drill glue. The contract logic (meta narrowing, hit extraction,
// action resolution) lives in @/shared/blocks/drill so the embed entry reuses
// it without importing @/features — this module adds only what needs the
// studio runtime (router navigation, window).

import type { NavigateFunction } from 'react-router';
import type { DrillAction } from '@/shared/blocks/drill';

export {
  chartHit,
  drillMetaOf,
  parseDrillLanding,
  pivotHit,
  resolveDrill,
  tableRowHit,
} from '@/shared/blocks/drill';
export type { DrillAction, DrillHit, DrillMeta, DrillMode } from '@/shared/blocks/drill';

/**
 * Perform a resolved navigate action: internal hrefs (`/dashboards/…`) go
 * through the router, external http(s) URLs through the window (new tab gets
 * noopener — the target must never reach back into the studio).
 */
export function performNavigation(
  action: Extract<DrillAction, { kind: 'navigate' }>,
  navigate: NavigateFunction,
): void {
  if (action.href.startsWith('/')) {
    navigate(action.href);
    return;
  }
  if (action.newTab) {
    window.open(action.href, '_blank', 'noopener,noreferrer');
  } else {
    window.location.assign(action.href);
  }
}
