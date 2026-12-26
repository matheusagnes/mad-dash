import { useTranslation } from 'react-i18next';
import { Badge } from '@/shared/ui/badge';
import type { ChangeStatus as Status } from './api';

const LOOKS = {
  draft: 'outline',
  confirmed: 'secondary',
  sending: 'secondary',
  done: 'secondary',
  failed: 'destructive',
  unknown: 'destructive',
} as const;

export function ChangeStatus({ status }: { status: Status }) {
  const { t } = useTranslation('ads');
  return <Badge variant={LOOKS[status]}>{t(`statuses.${status}`)}</Badge>;
}
