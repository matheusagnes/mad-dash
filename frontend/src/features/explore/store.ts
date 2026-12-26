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
  isColumnStep,
  isConditionStep,
  isGroupStep,
  isJoinStep,
  stagesOf,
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

  /** Which question of the chain gets the new steps. Null: the last one. */
  stage: number | null;
  setStage: (stage: number | null) => void;
  /** Adds a step at the end of the stage, or starts another question after the last one. */
  addStep: (step: ExploreStepInput) => void;
  /** Drops a question of the chain and the ones after it, which are about its answer. */
  dropStage: (stage: number) => void;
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

/** The conditions, and the sources and the columns that they may be about. */
const choosesRows = (step: ExploreStep) =>
  isConditionStep(step) || isColumnStep(step) || isJoinStep(step);

/** Where the steps of a question of the chain end. */
function stageEnd(steps: ExploreStep[], stage: number | null): number {
  let seen = 0;
  const end = steps.findIndex((step) => step.kind === 'next' && seen++ === stage);
  return end === -1 ? steps.length : end;
}

/** After the last join of the question, or where it begins. */
function joinsEnd(steps: ExploreStep[], end: number): number {
  const begin = steps.slice(0, end).findLastIndex((step) => step.kind === 'next') + 1;
  const last = steps.slice(begin, end).findLastIndex(isJoinStep);
  return begin + last + 1;
}

const withId = (step: ExploreStepInput): ExploreStep =>
  ({ ...step, id: nextStepId() }) as ExploreStep;

export const useExploreStore = create<ExploreState>()((set, get) => {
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
    stage: null,

    hydrate: (question) =>
      set({ question, past: [], future: [], lastCoalesceKey: null, stage: null }),

    reset: () =>
      set({
        question: emptyQuestion(),
        past: [],
        future: [],
        lastCoalesceKey: null,
        stage: null,
      }),

    setStage: (stage) => set({ stage }),

    // A new source invalidates every ref in the chain, so the steps go with
    // it — silently keeping refs that no longer resolve would 422 on the next
    // preview with an error the user cannot connect to anything they did.
    setSource: (source) => commit((q) => ({ source, steps: [], viz: q.viz })),

    setViz: (viz) => commit((q) => (q.viz === viz ? q : { ...q, viz })),

    forceViz: (viz) =>
      set((state) =>
        state.question.viz === viz ? state : { question: { ...state.question, viz } },
      ),

    addStep: (step) => {
      const { stage } = get();
      commit((q) => {
        const end = step.kind === 'next' ? q.steps.length : stageEnd(q.steps, stage);
        const at = step.kind === 'join' ? joinsEnd(q.steps, end) : end;
        return { ...q, steps: q.steps.toSpliced(at, 0, withId(step)) };
      });
      if (step.kind === 'next') set({ stage: null });
    },

    dropStage: (stage) => {
      commit((q) => ({ ...q, steps: q.steps.slice(0, stageEnd(q.steps, stage - 1)) }));
      set({ stage: null });
    },

    addSteps: (steps) =>
      commit((q) => (steps.length === 0 ? q : { ...q, steps: [...q.steps, ...steps.map(withId)] })),

    applyGuidedQuestion: (steps, viz) =>
      commit((q) => ({
        ...q,
        viz,
        steps: [...stagesOf(q.steps)[0].filter(choosesRows), ...steps.map(withId)],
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
