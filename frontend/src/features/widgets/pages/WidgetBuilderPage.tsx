/**
 * Builder routes.
 *
 * /widgets/new?kind=sql&datasource=<ulid>   — fresh SQL draft
 * /widgets/new?kind=model&dataset=<ulid>    — fresh model draft (M2)
 * /widgets/new?kind=pivot&dataset=<ulid>    — fresh pivot draft (M4)
 * /widgets/:ulid/edit — loads the widget and hydrates the store before
 * rendering the kind's shell. `show` includes the spec only for an editor
 * (the spec IS the SQL), so a viewer who reaches this URL gets the
 * "not editable" empty state rather than a builder with nothing in it.
 */
import { useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, Navigate, useParams, useSearchParams } from 'react-router';
import { Hourglass } from 'lucide-react';
import { takeHandoff, type BuilderHandoff } from '@/features/explore/lib/handoff';
import { ApiError } from '@/lib/http';
import { Button } from '@/shared/ui/button';
import { EmptyState } from '@/shared/ui/empty-state';
import { Skeleton } from '@/shared/ui/skeleton';
import { useBuilderStore } from '../builder-store';
import { BuilderShell } from '../components/BuilderShell';
import { ModelBuilderShell } from '../components/model/ModelBuilderShell';
import { PivotBuilderShell } from '../components/pivot/PivotBuilderShell';
import { useWidget } from '../queries';
import { WIDGET_KINDS, type WidgetKind } from '../types';

const IMPLEMENTED_KINDS: readonly WidgetKind[] = ['sql', 'model', 'pivot'];

function ShellForKind({ kind }: { kind: WidgetKind }) {
  if (kind === 'pivot') return <PivotBuilderShell />;
  return kind === 'model' ? <ModelBuilderShell /> : <BuilderShell />;
}

function ComingSoon({ kind }: { kind: WidgetKind }) {
  const { t } = useTranslation('builder');
  return (
    <EmptyState
      icon={Hourglass}
      title={t(`kinds.${kind}`)}
      description={t('chooser.comingSoon')}
      action={
        <Button asChild variant="outline">
          <Link to="/widgets">{t('back')}</Link>
        </Button>
      }
    />
  );
}

export function WidgetNewPage() {
  const [params] = useSearchParams();
  if (!params.has('kind')) return <Navigate to="/explore?new=1" replace />;
  return <WidgetDraftPage />;
}

function WidgetDraftPage() {
  const [searchParams] = useSearchParams();
  const init = useBuilderStore((s) => s.init);
  const [ready, setReady] = useState(false);

  const rawKind = searchParams.get('kind') ?? 'sql';
  const kind: WidgetKind = (WIDGET_KINDS as readonly string[]).includes(rawKind)
    ? (rawKind as WidgetKind)
    : 'sql';
  const dataSourceUlid = searchParams.get('datasource');
  const datasetUlid = searchParams.get('dataset');

  // "Abrir no editor completo" hands an ephemeral /explore question over in
  // sessionStorage (a spec is far too big for a bookmarkable URL). Reading it
  // is destructive — a stale hand-off must never hijack the next draft — so it
  // happens ONCE per mount, in a lazy ref rather than inside the effect, which
  // StrictMode runs twice in development.
  const handoffRef = useRef<BuilderHandoff | null | undefined>(undefined);
  if (handoffRef.current === undefined) handoffRef.current = takeHandoff();

  useEffect(() => {
    if (IMPLEMENTED_KINDS.includes(kind)) {
      const handoff = handoffRef.current ?? null;
      init(
        handoff !== null && handoff.kind === kind
          ? { kind, datasetUlid: handoff.datasetUlid, spec: handoff.spec }
          : { kind, dataSourceUlid, datasetUlid },
      );
      // Gate the shell until the store holds THIS route's draft (the store is
      // a singleton; without the gate one frame of a previous draft leaks).
      // eslint-disable-next-line react-hooks/set-state-in-effect -- init() is an external-store write; the flag must flip only after it ran
      setReady(true);
    }
  }, [init, kind, dataSourceUlid, datasetUlid]);

  if (!IMPLEMENTED_KINDS.includes(kind)) return <ComingSoon kind={kind} />;

  if (!ready) return null;
  return <ShellForKind kind={kind} />;
}

export function WidgetEditPage() {
  const { t } = useTranslation('builder');
  const { t: tErrors } = useTranslation('errors');
  const { ulid } = useParams<{ ulid: string }>();
  const query = useWidget(ulid);
  const init = useBuilderStore((s) => s.init);
  const hydratedUlid = useBuilderStore((s) => s.widgetUlid);

  const widget = query.data;

  useEffect(() => {
    // Hydrate once per widget; re-hydrating on every refetch would wipe the
    // user's undo history mid-edit. No spec (a caller below editor) means
    // there is nothing to hydrate — see the empty state below.
    if (widget?.spec && widget.permissions?.canEdit !== false && hydratedUlid !== widget.ulid) {
      init({
        kind: widget.kind,
        widgetUlid: widget.ulid,
        dataSourceUlid: widget.dataSource?.ulid ?? null,
        datasetUlid: widget.dataset?.ulid ?? null,
        name: widget.name,
        description: widget.description,
        spec: widget.spec,
      });
    }
  }, [widget, hydratedUlid, init]);

  if (widget?.permissions?.canEdit === false)
    return <Navigate to={`/widgets/${widget.ulid}`} replace />;

  if (query.isPending) {
    return (
      <div className="flex flex-col gap-4" aria-hidden>
        <Skeleton className="h-10 w-72" />
        <Skeleton className="h-64" />
      </div>
    );
  }

  // No spec on the wire = the caller is below editor. Nothing to hydrate, and
  // every save route would refuse them anyway.
  if (widget && !widget.spec) return <Navigate to={`/widgets/${widget.ulid}`} replace />;
  if (query.isError || !widget) {
    return (
      <EmptyState
        icon={Hourglass}
        title={widget && !widget.spec ? tErrors('auth.forbidden') : tErrors('widget.not_found')}
        description={
          query.error instanceof ApiError ? query.error.message : tErrors('http.unexpected')
        }
        action={
          <Button asChild variant="outline">
            <Link to="/widgets">{t('back')}</Link>
          </Button>
        }
      />
    );
  }

  if (!IMPLEMENTED_KINDS.includes(widget.kind)) return <ComingSoon kind={widget.kind} />;

  if (hydratedUlid !== widget.ulid) return null;
  return <ShellForKind kind={widget.kind} />;
}
