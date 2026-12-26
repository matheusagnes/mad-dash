import {
  emptyQuestion,
  emptySource,
  type ExploreSource,
  type ExploreStep,
  type ExploreStepInput,
  type ExploreViz,
} from '../types';
import { encodeQuestion, QUESTION_PARAM, stepIdAt } from './url-state';

/** The address of a question that is not open yet. */
export const questionHref = (
  source: Partial<ExploreSource>,
  steps: ExploreStepInput[],
  viz: ExploreViz = 'table',
) =>
  `/explore?${QUESTION_PARAM}=${encodeQuestion({
    ...emptyQuestion(),
    source: { ...emptySource(), ...source },
    steps: steps.map((step, index) => ({ ...step, id: stepIdAt(index) }) as ExploreStep),
    viz,
  })}`;
