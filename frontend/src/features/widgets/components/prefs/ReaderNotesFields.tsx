import { useId } from 'react';
import { useTranslation } from 'react-i18next';
import { readerInfoText } from '@/shared/layout/reader-info';
import { Label } from '@/shared/ui/label';
import { Input } from '@/shared/ui/input';
import { useBuilderStore } from '../../builder-store';

export function ReaderNotesFields() {
  const id = useId();
  const { i18n } = useTranslation();
  const text = readerInfoText(i18n.resolvedLanguage || i18n.language);
  const notes = useBuilderStore((s) => s.draft.display.style.readerNotes);
  const update = (key: 'definition' | 'source', value: string) =>
    useBuilderStore
      .getState()
      .patchStyle({ readerNotes: { ...notes, [key]: value } }, `readerNotes.${key}`);
  return (
    <details className="rounded-lg border p-3">
      <summary className="cursor-pointer text-sm font-semibold">{text.editTitle}</summary>
      <p id={`${id}-hint`} className="my-3 text-xs text-foreground">
        {text.editHint}
      </p>
      <div className="flex flex-col gap-2">
        <Label htmlFor={`${id}-definition`}>{text.definition}</Label>
        <textarea
          className="w-full rounded-md border border-input bg-background px-3 py-2 text-sm focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
          id={`${id}-definition`}
          maxLength={2000}
          rows={4}
          value={notes?.definition ?? ''}
          placeholder={text.definitionHint}
          aria-describedby={`${id}-hint`}
          onChange={(e) => update('definition', e.target.value)}
          onBlur={() => useBuilderStore.getState().endCoalesce()}
        />
        <Label htmlFor={`${id}-source`}>{text.source}</Label>
        <Input
          id={`${id}-source`}
          maxLength={300}
          value={notes?.source ?? ''}
          placeholder={text.sourceHint}
          aria-describedby={`${id}-hint`}
          onChange={(e) => update('source', e.target.value)}
          onBlur={() => useBuilderStore.getState().endCoalesce()}
        />
      </div>
    </details>
  );
}
