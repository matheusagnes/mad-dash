import { useTranslation } from 'react-i18next';
import { errorText } from '@/lib/error-text';
import { toast } from '@/shared/ui/sonner';
import { useUpdateDataset } from '../queries';
import { definitionOf, type Dataset } from '../types';
import { NativeSelect } from './NativeSelect';

/** Puts the records of the model in the general search. It is saved at once, like the owner. */
export function SearchFieldPicker({ dataset }: { dataset: Dataset }) {
  const { t } = useTranslation('models');
  const update = useUpdateDataset(dataset.ulid);
  const texts = definitionOf(dataset).fields.filter(({ type }) => type === 'string');
  return (
    <label className="flex w-full max-w-xs flex-col gap-1 text-xs text-muted-foreground">
      {t('searchField.label')}
      <NativeSelect
        value={dataset.searchField ?? ''}
        disabled={update.isPending}
        onChange={({ target }) =>
          update.mutate(
            { searchField: target.value || null },
            {
              onSuccess: () => void toast.success(t('searchField.saved')),
              onError: (error) => void toast.error(errorText(error)),
            },
          )
        }
      >
        <option value="">{t('searchField.none')}</option>
        {texts.map(({ name, label }) => (
          <option key={name} value={name}>
            {label}
          </option>
        ))}
      </NativeSelect>
      <span>{t('searchField.hint')}</span>
    </label>
  );
}
