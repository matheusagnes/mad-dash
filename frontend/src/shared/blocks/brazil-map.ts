import { BRAZIL_STATES, BRAZIL_VIEW } from './brazil-states';
import { getBlockLocale } from './format';
import type { MapBrDatum } from './types';

export interface Outline {
  /** The UF, the number of a municipality, or the code of another place. */
  id: string;
  name: string;
  /** Empty for a municipality that is newer than the drawing. */
  path: string;
  /** Where its name goes, when it fits. */
  at?: [x: number, y: number];
}

export interface Drawing {
  view: string;
  places: Outline[];
}

/** The names do not fit in these. They are in the title of the state and in the data. */
export const SMALL_STATES = new Set(['AL', 'DF', 'ES', 'PB', 'PE', 'RJ', 'RN', 'SE']);

export const STATES: Drawing = {
  view: BRAZIL_VIEW,
  places: Object.entries(BRAZIL_STATES).map(([uf, [path, x, y]]) => ({
    id: uf,
    name: uf,
    path,
    at: SMALL_STATES.has(uf) ? undefined : [x, y],
  })),
};

/** What the server has for each place: its code, name and outline, and the name of a country in English and in Spanish. */
export interface OutlineFile {
  view: string;
  places: string[][];
}

const PATH = /^[MLHVZmlhvz0-9 .,-]*$/;
const VIEW = /^-?[\d.]+( -?[\d.]+){3}$/;

/** The drawing of a map that somebody sent is in a block, so nothing but numbers goes on. */
export const drawingOf = ({ view, places }: OutlineFile): Drawing => {
  const locale = getBlockLocale();
  const other = locale.startsWith('en') ? 3 : locale.startsWith('es') ? 4 : 1;
  return {
    view: VIEW.test(view) ? view : BRAZIL_VIEW,
    places: places.map((place) => ({
      id: place[0] ?? '',
      name: place[other] || (place[1] ?? ''),
      path: PATH.test(place[2] ?? '') ? (place[2] ?? '') : '',
    })),
  };
};

export const placeId = (place: MapBrDatum) => place.code ?? place.uf ?? '';
export const placeName = (place: MapBrDatum) => place.name ?? place.uf ?? place.code ?? '';

/** The radius of a pin, as a share of the width of the map: its area follows the number. */
export function pinRadius(value: number | undefined, most: number): number {
  if (value === undefined || !(most > 0)) return 0.008;
  return 0.006 + 0.022 * Math.sqrt(Math.max(0, value) / most);
}
