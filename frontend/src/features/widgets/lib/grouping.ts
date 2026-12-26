/** How a field is grouped: by a period of a date, by what comes around, or by ranges of a number. */
import type { FieldType } from '@/features/datasets/types';
import type { ColumnType } from '../types';

export const BUCKETS = [
  'hour',
  'day',
  'week',
  'month',
  'quarter',
  'year',
  'hour-of-day',
  'day-of-week',
  'month-of-year',
  'range',
] as const;
export type Bucket = (typeof BUCKETS)[number];

/** The buckets that are periods of the calendar, one after the other. */
export const CALENDAR = ['day', 'week', 'month', 'quarter', 'year'] as const;
export type CalendarUnit = (typeof CALENDAR)[number];

export const isCalendar = (bucket: Bucket): bucket is CalendarUnit =>
  (CALENDAR as readonly Bucket[]).includes(bucket);

export interface Grouping {
  bucket?: Bucket;
  /** How wide each range is; absent, the server chooses it from the numbers. */
  step?: number;
}

/** The buckets that a field of this type may have, none for texts. */
export function bucketsFor(type: ColumnType | FieldType | undefined): readonly Bucket[] {
  switch (type) {
    case 'number':
      return ['range'];
    case 'date':
      return BUCKETS.filter((bucket) => bucket !== 'range' && !bucket.startsWith('hour'));
    case 'datetime':
      return BUCKETS.filter((bucket) => bucket !== 'range');
    default:
      return [];
  }
}

/** Only the grouping of a dimension, without the keys that say nothing. */
export function groupingOf({ bucket, step }: Grouping): Grouping {
  return {
    ...(bucket !== undefined ? { bucket } : {}),
    ...(bucket === 'range' && step !== undefined && step > 0 ? { step } : {}),
  };
}
