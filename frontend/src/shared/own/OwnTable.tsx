import { useMemo } from 'react';
import { useTranslation } from 'react-i18next';
import type { TableBlock } from '../blocks/types';
import { ownData } from './data';
import { OwnFrame } from './OwnFrame';

/** The rows of a table, drawn by the code that its author wrote. */
export function OwnTable({ block, code }: { block: TableBlock; code: string }) {
  const { t } = useTranslation('own');
  const state = useMemo(() => ownData(block) ?? {}, [block]);
  return <OwnFrame code={code} title={block.title || t('card')} state={state} />;
}
