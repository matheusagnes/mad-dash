import { useDeferredValue, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useWidget, useWidgets } from '../../queries';
import { ChoiceField, TextField } from './fields';

/** Another card, whose number this one is read against or made with. */
export function CardPicker({
  value,
  onChange,
}: {
  value?: string;
  onChange: (ulid: string, name: string) => void;
}) {
  const { t } = useTranslation('builder');
  const [search, setSearch] = useState('');
  const { data, isError } = useWidgets({ search: useDeferredValue(search), perPage: 20 });
  const { data: chosen } = useWidget(value);
  const found = (data?.widgets ?? []).filter(
    ({ ulid, unreadable }) => ulid !== value && !unreadable,
  );
  return (
    <>
      <TextField
        label={t('goals.cardSearch')}
        maxLength={100}
        value={search}
        onChange={(text) => setSearch(text ?? '')}
      />
      <ChoiceField
        label={t('goals.card')}
        hint={t(isError ? 'goals.cardFailed' : 'goals.cardHint')}
        value={value ?? ''}
        onChange={(ulid) =>
          ulid && onChange(ulid, found.find((card) => card.ulid === ulid)?.name ?? '')
        }
        options={[
          value
            ? { value, label: chosen?.name ?? t('goals.cardUnknown') }
            : { value: '', label: t('goals.cardNone') },
          ...found.map(({ ulid, name }) => ({ value: ulid, label: name })),
        ]}
      />
    </>
  );
}
