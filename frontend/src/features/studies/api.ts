// What a language model does by itself for a person: a research, or a presentation of a dashboard.
import { api, getBlob } from '@/lib/http';
import type { Block } from '@/shared/blocks/types';
import type { FilterValues } from '@/shared/filters/filters';

export type StudyStatus = 'planning' | 'planned' | 'running' | 'ready' | 'failed';

export interface StudySummary {
  ulid: string;
  kind: 'research' | 'presentation';
  title: string;
  question: string;
  /** Of a presentation. */
  dashboard: string | null;
  status: StudyStatus;
  /** What ended it early: a limit, or the person. */
  cut: 'stopped' | 'time' | 'queries' | 'tokens' | 'limit' | null;
  /** Why there is nothing, or why a part is missing. */
  error: string | null;
  /** The person asked for the end, and it did not come yet. */
  stopping: boolean;
  pages: number;
  createdAt: string;
}

export interface StudyPage {
  title: string;
  text: string;
  /** Up to 10, how much it answers the question. Only of a research. */
  score?: number;
  why?: string;
  block: Block;
  source: {
    dataset?: string;
    widget?: string;
    dashboard?: string;
    name: string;
    verified?: boolean;
  };
  generatedAt: string | null;
  rows: number;
  /** Rows were left out. */
  incomplete?: boolean;
}

export interface Study extends StudySummary {
  plan: string[];
  /** Null for a page whose data the person may not read any more. */
  found: (StudyPage | null)[];
  /** Each paragraph says which pages it is about, from 1. */
  report: { text: string; pages: number[] }[];
  queries: number;
  calls: number;
  tokens: number;
  limits: { queries: number; tokens: number; seconds: number };
}

export type NewStudy =
  | { question: string; locale: string }
  | { dashboard: string; question?: string; filters: FilterValues; locale: string };

export const isWorking = ({ status }: Pick<StudySummary, 'status'>) =>
  status === 'planning' || status === 'running';

/** The most questions of a plan, and letters of each one. */
export const MAX_PLAN = 8;
export const MAX_STEP = 200;

const root = '/api/v1/ai/studies';

export const studiesApi = {
  list: () => api.get<StudySummary[]>(root),
  find: (ulid: string) => api.get<Study>(`${root}/${ulid}`),
  create: (study: NewStudy) => api.post<Study>(root, study),
  start: (ulid: string, plan: string[]) => api.post<Study>(`${root}/${ulid}/start`, { plan }),
  stop: (ulid: string) => api.post<Study>(`${root}/${ulid}/stop`),
  delete: (ulid: string) => api.delete<void>(`${root}/${ulid}`),
  file: (ulid: string) => getBlob(`${root}/${ulid}/file`),
};
