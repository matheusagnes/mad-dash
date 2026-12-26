import { useTranslation } from 'react-i18next';
import type { Rhythm } from '../types';

export function useSay() {
  const { t, i18n } = useTranslation('lake');
  const number = new Intl.NumberFormat(i18n.language);
  return {
    rows: (count: number | null) =>
      count === null ? t('rowsUnknown') : t('rows', { count, rows: number.format(count) }),
    count: (count: number) => number.format(count),
    size: (bytes: number | null) => {
      if (bytes === null) return '—';
      const units = ['B', 'KB', 'MB', 'GB', 'TB'];
      const step = bytes < 1 ? 0 : Math.min(units.length - 1, Math.floor(Math.log2(bytes) / 10));
      const value = new Intl.NumberFormat(i18n.language, {
        maximumFractionDigits: step > 2 ? 1 : 0,
      });
      return `${value.format(bytes / 1024 ** step)} ${units[step]}`;
    },
    moment: (iso: string | null) =>
      iso === null
        ? '—'
        : new Intl.DateTimeFormat(i18n.language, { dateStyle: 'short', timeStyle: 'short' }).format(
            new Date(iso),
          ),
    rhythm: (rhythm: Rhythm | null) => {
      if (rhythm === null) return t('rhythm.manual');
      const hour = `${String(rhythm.hour ?? 0).padStart(2, '0')}:00`;
      switch (rhythm.kind) {
        case 'interval':
          return (rhythm.minutes ?? 60) % 60 === 0
            ? t('rhythm.saysHours', { count: (rhythm.minutes ?? 60) / 60 })
            : t('rhythm.saysMinutes', { count: rhythm.minutes });
        case 'weekly':
          return t('rhythm.saysWeekly', { day: t(`rhythm.days.${rhythm.weekday ?? 1}`), hour });
        case 'monthly':
          return t('rhythm.saysMonthly', { day: rhythm.monthday ?? 1, hour });
        default:
          return t('rhythm.saysDaily', { hour });
      }
    },
  };
}
