import { Spots } from '@/shared/layout/Spots';
import type { Spot } from '@/shared/layout/sources';
import { useAnswers } from '../lib/card';
import type { DashboardFilterDef, LayoutBinding } from '../types';

interface Props {
  spots: Array<Spot<LayoutBinding>>;
  dashUlid: string;
  defs: DashboardFilterDef[];
  mode?: 'draft';
}

/** The numbers over a picture, with the filters of the dashboard. */
export function LiveSpots({ spots, dashUlid, defs, mode }: Props) {
  const { answers } = useAnswers(spots, dashUlid, defs, mode);
  return <Spots spots={spots} answers={answers} />;
}
