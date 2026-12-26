import type { EventNumber } from '@/shared/blocks/types';
import type { Formats } from '@/shared/formats';
import type { Brand, Look } from '@/shared/look';

/** A timeline as visitors get it: behind a public link, and inside of an iframe. */
export interface ShownTimeline {
  name: string;
  description: string | null;
  icon: string;
  color: string;
  /** From the last one. */
  events: ShownEvent[];
  /** There are older ones, which are not here. */
  more: boolean;
  locale: string | null;
  timezone: string | null;
  formats?: Formats;
  brand?: Brand;
  look?: Look;
}

export interface ShownEvent {
  title: string;
  description: string | null;
  icon: string;
  color: string;
  /** YYYY-MM-DD, or YYYY-MM-DDTHH:mm, on the clock of the organization. */
  at: string;
  allDay: boolean;
  number?: EventNumber;
}
