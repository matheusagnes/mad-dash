import { BRAZIL_STATES, BRAZIL_VIEW } from './brazil-states';
import type { MapBrDatum } from './types';

export interface Outline {
  /** The UF, or the number of a municipality. */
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

/** What the server has for each state: [number, name, outline]. */
export interface OutlineFile {
  view: string;
  places: Array<[string, string, string]>;
}

export const drawingOf = ({ view, places }: OutlineFile): Drawing => ({
  view,
  places: places.map(([id, name, path]) => ({ id, name, path })),
});

export const placeId = (place: MapBrDatum) => place.code ?? place.uf;
export const placeName = (place: MapBrDatum) => place.name ?? place.uf;
