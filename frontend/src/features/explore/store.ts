/**
 * Explore store (zustand) — the ephemeral question and its history.
 *
 * Nothing server-shaped lives here: the rendered block, the source catalog
 * and the save mutations stay in TanStack Query. What this store owns is the
 * step chain the user is building, plus undo/redo over it.
 *
 * Every mutation funnels through `commit()`, which snapshots the previous
 * question into `past` (cap 50) and clears `future`. Consecutive commits
 * sharing a `coalesce` key collapse into ONE undo entry, so typing a filter
 * value is one step back, not twelve. `hydrate()` records no history: it is
 * how a link or a refresh restores a question, not a user edit.
 */
import { create } from 'zustand';
import { onSessionReset } from '@/lib/session-lifecycle';
import {
  emptyQuestion,
  isConditionStep,
  isGroupStep,
  type ExploreQuestion,
  type ExploreSource,
  type ExploreStep,
  type ExploreStepInput,
  type ExploreStepPatch,
  type ExploreViz,
} from './types';

const HISTORY_CAP = 50;

let idSeq = 0;
/** Per-session step id (never on the wire — see lib/url-state). */
export const nextStepId = (): string => `st${++idSeq}`;

/** Resets the id counter — tests only, so ids are predictable. */
export function resetStepIds(): void {
  idSeq = 0;
}

interface CommitOptions {
  /** Consecutive commits with the same key collapse into one undo entry. */
  coalesce?: string;
}

export interface ExploreState {
  question: ExploreQuestion;
  past: ExploreQuestion[];
  future: ExploreQuestion[];
  lastCoalesceKey: string | null;

  /** Replaces the whole question WITHOUT recording history (link / refresh). */
  hydrate: (question: ExploreQuestion) => void;
  /** Back to an untouched question (history included). */
  reset: () => void;

  setSource: (source: ExploreSource) => void;
  setViz: (viz: ExploreViz) => void;
  /**
   * Viz correction that is NOT a user edit: a step change can strand the
   * current viz (dropping the last metric leaves `kpis` impossible). Patched
   * in place, WITHOUT history — recording it would make undo land on the
   * stranded state, get corrected again, and eat the redo stack.
   */
  forceViz: (viz: ExploreViz) => void;

  /** Appends a step; returns nothing (the caller reads the store back). */
  addStep: (step: ExploreStepInput) => void;
  /** Appends several steps as ONE undo entry (a drill emits one per key). */
  addSteps: (steps: ExploreStepInput[]) => void;
  /** A reviewed question replaces projections as one undo entry, retaining filters. */
  applyGuidedQuestion: (steps: ExploreStepInput[], viz: ExploreViz) => void;
  updateStep: (id: string, patch: ExploreStepPatch, options?: CommitOptions) => void;
  removeStep: (id: string) => void;
  /** Drops the last step — the breadcrumb's "undo the last thing I did". */
  popStep: () => void;
  /** Keeps the chain up to and including `id` (breadcrumb rewind). */
  truncateAfter: (id: string) => void;
  /** Ends the current coalescing run (input blur). */
  endCoalesce: () => void;

  undo: () => void;
  redo: () => void;
}

const withId = (step: ExploreStepInput): ExploreStep =>
  ({ ...step, id: nextStepId() }) as ExploreStep;

export const useExploreStore = create<ExploreState>()((set) => {
  const commit = (
    next: (question: ExploreQuestion) => ExploreQuestion,
    options: CommitOptions = {},
  ) =>
    set((state) => {
      const question = next(state.question);
      if (question === state.question) return state;
      const coalesced =
        options.coalesce !== undefined && options.coalesce === state.lastCoalesceKey;
      return {
        question,
        past: coalesced ? state.past : [...state.past, state.question].slice(-HISTORY_CAP),
        future: [],
        lastCoalesceKey: options.coalesce ?? null,
      };
    });

  return {
    question: emptyQuestion(),
    past: [],
    future: [],
    lastCoalesceKey: null,

    hydrate: (question) => set({ question, past: [], future: [], lastCoalesceKey: null }),

    reset: () => set({ question: emptyQuestion(), past: [], future: [], lastCoalesceKey: null }),

    // A new source invalidates every ref in the chain, so the steps go with
    // it — silently keeping refs that no longer resolve would 422 on the next
    // preview with an error the user cannot connect to anything they did.
    setSource: (source) => commit((q) => ({ ...q, source, steps: [] })),

    setViz: (viz) => commit((q) => (q.viz === viz ? q : { ...q, viz })),

    forceViz: (viz) =>
      set((state) =>
        state.question.viz === viz ? state : { question: { ...state.question, viz } },
      ),

    addStep: (step) => commit((q) => ({ ...q, steps: [...q.steps, withId(step)] })),

    addSteps: (steps) =>
      commit((q) => (steps.length === 0 ? q : { ...q, steps: [...q.steps, ...steps.map(withId)] })),

    applyGuidedQuestion: (steps, viz) =>
      commit((q) => ({
        ...q,
        viz,
        steps: [...q.steps.filter(isConditionStep), ...steps.map(withId)],
      })),

    updateStep: (id, patch, options) =>
      commit(
        (q) => ({
          ...q,
          steps: q.steps.map((step) =>
            step.id === id ? ({ ...step, ...patch, id, kind: step.kind } as ExploreStep) : step,
          ),
        }),
        options,
      ),

    removeStep: (id) =>
      commit((q) => {
        const steps = q.steps.filter((step) => step.id !== id);
        return steps.length === q.steps.length ? q : { ...q, steps };
      }),

    popStep: () =>
      commit((q) => (q.steps.length === 0 ? q : { ...q, steps: q.steps.slice(0, -1) })),

    truncateAfter: (id) =>
      commit((q) => {
        const index = q.steps.findIndex((step) => step.id === id);
        return index === -1 || index === q.steps.length - 1
          ? q
          : { ...q, steps: q.steps.slice(0, index + 1) };
      }),

    endCoalesce: () => set({ lastCoalesceKey: null }),

    undo: () =>
      set((state) => {
        const previous = state.past.at(-1);
        if (previous === undefined) return state;
        return {
          question: previous,
          past: state.past.slice(0, -1),
          future: [state.question, ...state.future].slice(0, HISTORY_CAP),
          lastCoalesceKey: null,
        };
      }),

    redo: () =>
      set((state) => {
        const [next, ...rest] = state.future;
        if (next === undefined) return state;
        return {
          question: next,
          past: [...state.past, state.question].slice(-HISTORY_CAP),
          future: rest,
          lastCoalesceKey: null,
        };
      }),
  };
});

/** The refs already grouped — a second group by the same field is a no-op. */
export function groupedFields(question: ExploreQuestion): string[] {
  return question.steps.filter(isGroupStep).map((step) => step.field);
}

// A different signed-in session must start without the previous draft or history.
onSessionReset(() => {
  useExploreStore.setState(useExploreStore.getInitialState(), true);
});
