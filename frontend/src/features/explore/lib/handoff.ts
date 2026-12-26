/**
 * "Abrir no editor completo" — handing an ephemeral question to the widget
 * builder.
 *
 * The builder hydrates from a spec, and a spec is far too big for a URL that
 * a user might bookmark, so the hand-off rides in sessionStorage and the
 * navigation carries only `?from=explore`. It is read ONCE (taking it clears
 * it), which keeps a stale hand-off from hijacking the next "novo widget".
 */
import type { WidgetKind, WidgetSpec } from '@/features/widgets/types';

export const HANDOFF_KEY = 'md.explore.handoff';

export interface BuilderHandoff {
  kind: WidgetKind;
  /** Null for a question about a saved one, which is in `spec`. */
  datasetUlid: string | null;
  dataSourceUlid: string | null;
  name: string;
  spec: WidgetSpec;
}

function storage(): Storage | null {
  try {
    return typeof sessionStorage === 'undefined' ? null : sessionStorage;
  } catch {
    return null;
  }
}

export function stashHandoff(handoff: BuilderHandoff): void {
  storage()?.setItem(HANDOFF_KEY, JSON.stringify(handoff));
}

/** The pending hand-off, consumed. */
export function takeHandoff(): BuilderHandoff | null {
  const store = storage();
  const raw = store?.getItem(HANDOFF_KEY);
  store?.removeItem(HANDOFF_KEY);
  if (typeof raw !== 'string' || raw === '') return null;
  try {
    const parsed: unknown = JSON.parse(raw);
    if (typeof parsed !== 'object' || parsed === null) return null;
    const handoff = parsed as Partial<BuilderHandoff>;
    if (typeof (handoff.datasetUlid ?? handoff.dataSourceUlid) !== 'string') return null;
    if (typeof handoff.kind !== 'string') return null;
    if (typeof handoff.spec !== 'object' || handoff.spec === null) return null;
    return {
      kind: handoff.kind,
      datasetUlid: handoff.datasetUlid ?? null,
      dataSourceUlid: handoff.dataSourceUlid ?? null,
      name: typeof handoff.name === 'string' ? handoff.name : '',
      spec: handoff.spec,
    };
  } catch {
    return null;
  }
}
