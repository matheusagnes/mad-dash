import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import type { ModelWidgetSpec } from '@/features/widgets/types';
import { stepSummary } from '@/features/explore/components/StepTrail';
import { TABLE_PARAM } from '@/features/explore/components/BackToTable';
import { questionFromWidget } from '@/features/explore/lib/from-widget';
import { encodeQuestion, QUESTION_PARAM } from '@/features/explore/lib/url-state';
import { useExploreCatalog, useStageCatalogs } from '@/features/explore/queries';
import { emptyQuestion, stagesOf, type ExploreStep } from '@/features/explore/types';
import { PHONE, useMediaQuery } from '@/lib/use-media-query';
import { Button } from '@/shared/ui/button';
import type { AskedQuestion } from '../types';
import { freeId, type Block, type BlockKind, type Flow } from './flow';
import { FlowList } from './FlowList';
import { FlowMap } from './FlowMap';
import { QuestionRows } from './QuestionRows';

const KINDS: [BlockKind, ExploreStep['kind'][]][] = [
  ['calculate', ['column']],
  ['filter', ['filter', 'segment']],
  ['group', ['group', 'aggregate', 'measure']],
  ['columns', ['calculate', 'sort', 'limit']],
];

/**
 * A question over a model has its blocks too, and the explorer is where they change: a table that is
 * made of it follows the model, which a query would not.
 */
export function QuestionFlow({ asked, made }: { asked: AskedQuestion; made: string | null }) {
  const { t, i18n } = useTranslation('transforms');
  const { t: say } = useTranslation(['explore', 'builder', 'period']);
  const isPhone = useMediaQuery(PHONE);
  const [chosen, setChosen] = useState<string | null>(null);
  let step = 0;
  const question =
    questionFromWidget(
      { spec: asked.spec as ModelWidgetSpec, dataset: { ulid: asked.datasetUlid } },
      () => `s${step++}`,
    ) ?? emptyQuestion();
  const catalog = useExploreCatalog(question.source);
  const catalogs = useStageCatalogs(question, catalog);

  const flow: Flow = { blocks: [], result: '' };
  const add = (kind: BlockKind, name: string, says: string, from: string[]) => {
    const block: Block = { id: freeId(flow, name), kind, from, says };
    flow.blocks.push(block);
    return block.id;
  };
  // The rows of a question exist where they were put together, which is at the end of each part of it.
  const ends = new Map<string, number>();
  let last = add('table', catalog.sourceName ?? t('flow.model'), t('flow.says.model'), []);
  stagesOf(question.steps).forEach((steps, at) => {
    const words = (some: ExploreStep[]) =>
      some.map((one) => stepSummary(one, catalogs[at] ?? [], say, i18n.language, steps)).join(', ');
    for (const one of steps) {
      if (one.kind !== 'join') continue;
      const { label, name } = one.join;
      const other = add('table', label || name, t('flow.says.table'), []);
      last = add('join', t('flow.kinds.join'), words([one]), [last, other]);
    }
    for (const [kind, of] of KINDS) {
      const some = steps.filter((one) => of.includes(one.kind));
      if (some.length > 0) last = add(kind, t(`flow.kinds.${kind}`), words(some), [last]);
    }
    ends.set(last, at);
  });
  flow.result = last;

  const at = chosen ?? flow.result;
  const shown = { flow, chosen, unfinished: null, onChoose: setChosen };
  const address = `/explore?${QUESTION_PARAM}=${encodeQuestion(question)}${made ? `&${TABLE_PARAM}=${made}` : ''}`;
  return (
    <div className="flex min-w-0 flex-col gap-4">
      <p className="text-sm text-muted-foreground">{t('ofQuestion')}</p>
      <div className="grid min-w-0 items-start gap-4 lg:grid-cols-[minmax(0,1fr)_17rem]">
        {!isPhone && <FlowMap {...shown} />}
        <FlowList {...shown} />
      </div>
      {ends.has(at) ? (
        <QuestionRows question={question} stage={ends.get(at) ?? 0} />
      ) : (
        <p className="text-sm text-muted-foreground">
          {t('flow.rowsAt', { what: [...ends.keys()].join(', ') })}
        </p>
      )}
      <Button asChild variant="outline" className="self-start">
        <Link to={address}>{t('flow.inExplorer')}</Link>
      </Button>
    </div>
  );
}
