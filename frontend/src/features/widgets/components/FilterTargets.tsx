/**
 * What a condition may be about, in the builder and in the explorer: a segment of the model,
 * which says its own conditions, or a field.
 */
import { useTranslation } from 'react-i18next';
import { SelectGroup, SelectItem, SelectLabel } from '@/shared/ui/select';

/** A field and a segment may have the same name. */
export const SEGMENT = 'segment:';

type Named = { name: string; label: string };

export function FilterTargets({
  fields,
  segments,
}: {
  fields: readonly Named[];
  segments: readonly Named[];
}) {
  const { t } = useTranslation('models');
  const items = (list: readonly Named[], prefix = '') =>
    list.map(({ name, label }) => (
      <SelectItem key={name} value={prefix + name}>
        {label}
      </SelectItem>
    ));
  if (segments.length === 0) return items(fields);
  return (
    <>
      <SelectGroup>
        <SelectLabel>{t('tabs.segments')}</SelectLabel>
        {items(segments, SEGMENT)}
      </SelectGroup>
      <SelectGroup>
        <SelectLabel>{t('tabs.fields')}</SelectLabel>
        {items(fields)}
      </SelectGroup>
    </>
  );
}
