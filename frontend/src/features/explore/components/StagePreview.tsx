/** The first rows that one step of the question gives to the next. */
import { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Eye } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { ApiError, errorKey } from '@/lib/http';
import { specHash } from '@/features/widgets/lib/spec-hash';
import { BlockRenderer } from '@/shared/blocks/BlockRenderer';
import { Button } from '@/shared/ui/button';
import { Popover, PopoverContent, PopoverTrigger } from '@/shared/ui/popover';
import { Skeleton } from '@/shared/ui/skeleton';
import { exploreApi } from '../api';
import { stageSpec } from '../lib/question-spec';
import type { ExploreQuestion } from '../types';

const ROWS = 10;

function FirstRows({ question, stage }: { question: ExploreQuestion; stage: number }) {
  const { t } = useTranslation('explore');
  const { t: tErrors } = useTranslation('errors');
  const spec = stageSpec(question, stage);
  const { source } = question;
  const preview = useQuery({
    queryKey: ['explore', 'stage', specHash([source, spec])],
    queryFn: ({ signal }) =>
      exploreApi.preview({ ...source, kind: 'model', spec, size: ROWS }, signal),
    retry: false,
    gcTime: 0,
  });

  if (preview.isPending) return <Skeleton className="h-40" aria-label={t('result.loading')} />;
  if (preview.isError) {
    const { error } = preview;
    return (
      <p role="alert" className="text-sm text-destructive">
        {error instanceof ApiError
          ? tErrors(errorKey(error), { defaultValue: error.message })
          : tErrors('http.unexpected')}
      </p>
    );
  }
  return (
    <div className="md-blocks max-h-80 overflow-auto">
      <BlockRenderer block={preview.data.block} />
    </div>
  );
}

export function StagePreview({
  question,
  stage,
  disabled,
}: {
  question: ExploreQuestion;
  stage: number;
  disabled: boolean;
}) {
  const { t } = useTranslation('explore');
  const [open, setOpen] = useState(false);
  const title = t('stage.preview', { n: stage + 1 });
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <Button
          type="button"
          size="icon"
          variant="ghost"
          className="h-6 w-6"
          disabled={disabled}
          aria-label={title}
          title={title}
        >
          <Eye aria-hidden className="h-3.5 w-3.5" />
        </Button>
      </PopoverTrigger>
      <PopoverContent aria-label={title} className="w-[min(92vw,40rem)]" align="end">
        <p className="mb-2 text-sm font-medium">{title}</p>
        <FirstRows question={question} stage={stage} />
        <p className="mt-2 text-xs text-muted-foreground">
          {t('stage.previewHint', { rows: ROWS })}
        </p>
      </PopoverContent>
    </Popover>
  );
}
