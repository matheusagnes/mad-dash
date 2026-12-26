/**
 * /explore — ad-hoc exploration ("perguntar sem salvar").
 *
 * Pick a source, chain steps, watch the result re-render. Nothing is written
 * to the database until you decide it is worth keeping, and the whole
 * question lives in the URL, so sharing the link shares the question (subject
 * to the colleague's own permissions — every request is theirs).
 *
 * Entry points it understands:
 *   /explore                                  fresh (or the session's question)
 *   /explore?q=<token>                        a shared question
 *   /explore?model=<ulid>                     start on a saved model
 *   /explore?datasource=<ulid>&table=<name>   start on a raw table
 *   /explore?widget=<ulid>                    start from a saved widget's spec
 *   /explore?question=<ulid>                  ask about the answer to a saved question
 */
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { CodeXml, Compass, Redo2, RotateCcw, Save, Share2, SquarePen, Undo2 } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { useNavigate, useSearchParams } from 'react-router';
import { toast } from 'sonner';
import type { DrillHit } from '@/shared/blocks/drill';
import { useCurrentRole, useReach } from '@/features/organizations/queries';
import { useWidget } from '@/features/widgets/queries';
import { Button } from '@/shared/ui/button';
import { Skeleton } from '@/shared/ui/skeleton';
import { ResultStage } from '../components/ResultStage';
import { BackToTable } from '../components/BackToTable';
import { GuidedQuestions } from '../components/GuidedQuestions';
import { QuestionSqlDialog } from '../components/QuestionSqlDialog';
import { QuestionSummary } from '../components/QuestionSummary';
import { SaveQuestionDialog } from '../components/SaveQuestionDialog';
import { SourcePicker } from '../components/SourcePicker';
import { StepAdders } from '../components/StepAdders';
import { StepTrail } from '../components/StepTrail';
import { VizSwitcher } from '../components/VizSwitcher';
import { catalogColumns } from '../lib/catalog';
import { detailQuestion, filterStepsFromHit } from '../lib/drill-steps';
import { questionFromWidget } from '../lib/from-widget';
import { stashHandoff } from '../lib/handoff';
import { isQuestionRunnable, questionKind, saveSpec } from '../lib/question-spec';
import {
  encodeQuestion,
  decodeQuestion,
  loadSession,
  QUESTION_PARAM,
  saveSession,
} from '../lib/url-state';
import { fallbackViz } from '../lib/viz-compat';
import { useExploreCatalog, useExplorePreview, useStageCatalogs } from '../queries';
import { nextStepId, useExploreStore } from '../store';
import { emptyQuestion, isJoinStep, isSourceReady, stagesOf, type ExploreQuestion } from '../types';

export function ExplorePage() {
  const { t } = useTranslation('explore');
  const navigate = useNavigate();
  const [searchParams, setSearchParams] = useSearchParams();

  const question = useExploreStore((s) => s.question);
  const store = useExploreStore();
  const canUndo = useExploreStore((s) => s.past.length > 0);
  const canRedo = useExploreStore((s) => s.future.length > 0);

  const [saveOpen, setSaveOpen] = useState(false);
  const [sqlOpen, setSqlOpen] = useState(false);
  // Readers ask what they want of the models, and keep nothing but the link.
  const { role } = useCurrentRole();
  const canSave = role !== null && role !== 'viewer';
  // The page of another system has no address to share, no SQL and no tables.
  const isInside = useReach().inside !== null;

  // The button that was chosen is not on the next screen, and the focus would be lost with it.
  const isReady = isSourceReady(question.source);
  // Who arrives by a link has chosen nothing, and starts at the top of the page.
  const hasChosen = useRef(false);
  useEffect(() => {
    if (!hasChosen.current) return;
    hasChosen.current = false;
    document.getElementById('main-content')?.focus({ preventScroll: true });
  }, [isReady]);

  // ---- restore: link → session → seeded source ----
  const widgetUlid = searchParams.get('widget');
  const questionUlid = searchParams.get('question');
  const widgetQuery = useWidget(widgetUlid ?? questionUlid ?? undefined);
  const restored = useRef(false);
  const hydrate = store.hydrate;

  useEffect(() => {
    if (restored.current) return;

    // An explicit creation action must never restore an unrelated old question.
    if (searchParams.get('new') === '1') {
      restored.current = true;
      hydrate(emptyQuestion());
      return;
    }

    const token = searchParams.get(QUESTION_PARAM);
    const fromLink = decodeQuestion(token);
    if (fromLink !== null) {
      restored.current = true;
      hydrate(fromLink);
      return;
    }

    const model = searchParams.get('model');
    const dataSourceUlid = searchParams.get('datasource');
    const table = searchParams.get('table');
    if (model !== null || (dataSourceUlid !== null && table !== null)) {
      restored.current = true;
      const seeded = emptyQuestion();
      seeded.source =
        model !== null
          ? { kind: 'dataset', datasetUlid: model, dataSourceUlid: null, table: null }
          : { kind: 'table', datasetUlid: null, dataSourceUlid, table };
      hydrate(seeded);
      return;
    }

    if (questionUlid !== null) {
      if (widgetQuery.data === undefined) return;
      restored.current = true;
      const seeded = emptyQuestion();
      seeded.source = {
        kind: 'question',
        datasetUlid: null,
        dataSourceUlid: widgetQuery.data.dataSource?.ulid ?? null,
        table: null,
        questionUlid,
      };
      hydrate(seeded);
      return;
    }

    if (widgetUlid !== null) {
      // Waits for the widget; the spec is what seeds the question.
      if (widgetQuery.data === undefined) return;
      restored.current = true;
      const widget = widgetQuery.data;
      const seeded = questionFromWidget(widget, nextStepId);
      if (seeded === null && !widget.spec && widget.dataset) {
        // Who only reads it is not told the question, and starts from its model.
        const fresh = emptyQuestion();
        fresh.source = {
          kind: 'dataset',
          datasetUlid: widget.dataset.ulid,
          dataSourceUlid: null,
          table: null,
        };
        hydrate(fresh);
      } else if (seeded === null) {
        toast.error(t('fromWidget.unsupported'));
        hydrate(emptyQuestion());
      } else {
        hydrate(seeded);
      }
      return;
    }

    restored.current = true;
    const session = loadSession();
    if (session !== null) hydrate(session);
  }, [searchParams, widgetUlid, questionUlid, widgetQuery.data, hydrate, t]);

  // ---- persist: URL (replace, so Back leaves /explore) + session ----
  useEffect(() => {
    if (!restored.current) return;
    const token = encodeQuestion(question);
    saveSession(question);
    setSearchParams(
      (params) => {
        const next = new URLSearchParams(params);
        next.set(QUESTION_PARAM, token);
        // The seeding params did their job; the token now carries everything.
        for (const key of ['model', 'datasource', 'table', 'widget', 'question', 'new'])
          next.delete(key);
        return next;
      },
      { replace: true },
    );
  }, [question, setSearchParams]);

  const catalog = useExploreCatalog(question.source);
  /** What the last question of the chain can name, which is what the result shows. */
  const catalogs = useStageCatalogs(question, catalog);
  const names = catalogs[catalogs.length - 1];
  const columns = useMemo(() => catalogColumns(names), [names]);
  // They begin with a metric, which the answer to a saved question does not have.
  const guided = question.source.kind !== 'question';
  const chained = question.steps.some((step) => step.kind === 'next');
  const preview = useExplorePreview(question);
  const runnable = isQuestionRunnable(question);

  // A step edit can strand the current viz (dropping the last metric leaves
  // `kpis` impossible). Falling back to `table` beats rendering nothing — and
  // the correction is NOT history (see store.forceViz).
  const forceViz = store.forceViz;
  useEffect(() => {
    forceViz(fallbackViz(question, columns));
  }, [question, columns, forceViz]);

  // ⌘Z / ⇧⌘Z — the same shortcuts the builder uses.
  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if (!(event.metaKey || event.ctrlKey) || event.key.toLowerCase() !== 'z') return;
      const target = event.target as HTMLElement | null;
      if (target?.closest('input, textarea, [contenteditable="true"]')) return;
      event.preventDefault();
      const state = useExploreStore.getState();
      if (event.shiftKey) state.redo();
      else state.undo();
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, []);

  const applyFilterHit = useCallback(
    (hit: DrillHit) => {
      const steps = filterStepsFromHit(hit, names, stagesOf(question.steps).at(-1));
      if (steps.length === 0) return;
      useExploreStore.getState().addSteps(steps);
    },
    [names, question.steps],
  );

  const applyDetailHit = useCallback(
    (hit: DrillHit) => {
      const next: ExploreQuestion = detailQuestion(question, hit, catalog.items, nextStepId);
      // One undo entry for the whole jump: it was one click.
      useExploreStore.setState((state) => ({
        question: next,
        past: [...state.past, state.question].slice(-50),
        future: [],
        lastCoalesceKey: null,
      }));
    },
    [question, catalog.items],
  );

  const share = () => {
    const url = `${window.location.origin}/explore?${QUESTION_PARAM}=${encodeQuestion(question)}`;
    void navigator.clipboard
      ?.writeText(url)
      .then(() => toast.success(t('actions.linkCopied')))
      .catch(() => toast.error(t('actions.linkFailed')));
  };

  const openInBuilder = () => {
    const { kind, datasetUlid, dataSourceUlid } = question.source;
    if (kind === 'table') {
      toast.error(t('actions.builderNeedsModel'));
      return;
    }
    stashHandoff({
      kind: questionKind(question),
      datasetUlid,
      dataSourceUlid,
      name: catalog.sourceName ?? '',
      spec: saveSpec(question),
    });
    void navigate(
      `/widgets/new?kind=${questionKind(question)}&${
        datasetUlid ? `dataset=${datasetUlid}` : `datasource=${dataSourceUlid}`
      }&from=explore`,
    );
  };

  if ((widgetUlid ?? questionUlid) !== null && widgetQuery.isPending) {
    return <Skeleton className="h-64" />;
  }

  if (!isReady) {
    return (
      <SourcePicker
        tables={canSave && !isInside}
        onPick={(source) => {
          hasChosen.current = true;
          store.setSource(source);
        }}
      />
    );
  }

  return (
    <div className="flex h-full min-h-0 flex-col gap-3">
      <header className="flex flex-wrap items-center gap-2">
        <h1 className="flex items-center gap-2 text-lg font-semibold">
          <Compass aria-hidden className="h-5 w-5 text-muted-foreground" />
          {t('title')}
        </h1>
        <span className="text-sm text-muted-foreground">{catalog.sourceName}</span>

        <div className="ml-auto flex flex-wrap items-center gap-1">
          <Button
            variant="ghost"
            size="icon"
            onClick={() => store.undo()}
            disabled={!canUndo}
            aria-label={t('actions.undo')}
            title="⌘Z"
          >
            <Undo2 aria-hidden className="h-4 w-4" />
          </Button>
          <Button
            variant="ghost"
            size="icon"
            onClick={() => store.redo()}
            disabled={!canRedo}
            aria-label={t('actions.redo')}
            title="⇧⌘Z"
          >
            <Redo2 aria-hidden className="h-4 w-4" />
          </Button>
          {!isInside && (
            <Button variant="ghost" size="icon" onClick={share} aria-label={t('actions.share')}>
              <Share2 aria-hidden className="h-4 w-4" />
            </Button>
          )}
          <Button
            variant="ghost"
            size="icon"
            onClick={() => {
              hasChosen.current = true;
              store.reset();
            }}
            aria-label={t('actions.newQuestion')}
          >
            <RotateCcw aria-hidden className="h-4 w-4" />
          </Button>
          {canSave && !isInside && (
            <>
              <Button variant="outline" size="sm" onClick={openInBuilder}>
                <SquarePen aria-hidden className="h-4 w-4" />
                {t('actions.openInBuilder')}
              </Button>
              <Button
                variant="outline"
                size="sm"
                onClick={() => setSqlOpen(true)}
                disabled={!runnable}
              >
                <CodeXml aria-hidden className="h-4 w-4" />
                {t('sql.action')}
              </Button>
            </>
          )}
          {canSave && (
            <Button size="sm" onClick={() => setSaveOpen(true)} disabled={!runnable}>
              <Save aria-hidden className="h-4 w-4" />
              {t('actions.save')}
            </Button>
          )}
        </div>
      </header>

      <BackToTable question={question} canUse={runnable} />
      <StepTrail
        question={question}
        catalogs={catalogs}
        dataSourceUlid={catalog.dataSourceUlid}
        sourceName={catalog.sourceName}
      />
      {runnable && !catalog.isPending && !catalog.isError && (
        <QuestionSummary question={question} catalog={names} />
      )}

      {!runnable && guided && !catalog.isPending && !catalog.isError && (
        <GuidedQuestions
          key={JSON.stringify(question.source)}
          question={question}
          catalog={catalog.items}
        />
      )}

      <div className="flex flex-wrap items-center justify-between gap-2">
        <StepAdders
          question={question}
          catalogs={catalogs}
          dataSourceUlid={catalog.dataSourceUlid}
        />
        {runnable && guided && !catalog.isError && (
          <GuidedQuestions
            key={JSON.stringify(question.source)}
            question={question}
            catalog={catalog.items}
            compact
          />
        )}
        <VizSwitcher question={question} columns={columns} onPick={store.setViz} />
      </div>

      <div className="min-h-0 flex-1 rounded-md border border-border p-3">
        <ResultStage
          preview={preview}
          catalog={names}
          runnable={runnable}
          joins={question.steps.some(isJoinStep)}
          question={question}
          onAdd={store.addSteps}
          onFilterBy={applyFilterHit}
          onDetail={chained ? undefined : applyDetailHit}
        />
      </div>

      {sqlOpen && (
        <QuestionSqlDialog
          question={question}
          dataSourceUlid={catalog.dataSourceUlid}
          onClose={() => setSqlOpen(false)}
        />
      )}

      {/* Mounted only while open, so the suggested name always reflects the
          source the question is on right now. */}
      {saveOpen && (
        <SaveQuestionDialog
          open
          onOpenChange={setSaveOpen}
          question={question}
          dashboard={searchParams.get('dashboard')}
          defaultName={t('save.defaultName', { source: catalog.sourceName ?? '' })}
        />
      )}
    </div>
  );
}
