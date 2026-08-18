import { beforeEach, describe, expect, it } from 'vitest';
import { resetStepIds, useExploreStore } from '../store';
import { emptyQuestion, isFilterStep, type ExploreSource } from '../types';

const MODEL: ExploreSource = {
  kind: 'dataset',
  datasetUlid: '01J000000000000000000000D1',
  dataSourceUlid: null,
  table: null,
};

const store = () => useExploreStore.getState();

beforeEach(() => {
  resetStepIds();
  useExploreStore.setState({
    question: emptyQuestion(),
    past: [],
    future: [],
    lastCoalesceKey: null,
  });
});

describe('explore store — the step chain', () => {
  it('appends steps in the order they were asked for', () => {
    store().setSource(MODEL);
    store().addStep({ kind: 'group', field: 'country' });
    store().addStep({ kind: 'aggregate', metric: 'revenue' });

    expect(store().question.steps.map((step) => step.kind)).toEqual(['group', 'aggregate']);
    expect(store().question.source).toEqual(MODEL);
  });

  it('drops the whole chain when the source changes', () => {
    store().setSource(MODEL);
    store().addStep({ kind: 'group', field: 'country' });

    store().setSource({ ...MODEL, datasetUlid: 'other' });

    expect(store().question.steps).toEqual([]);
  });

  it('edits a step in place, keeping its id and kind', () => {
    store().setSource(MODEL);
    store().addStep({
      kind: 'filter',
      field: 'country',
      fieldType: 'string',
      op: '=',
      value: 'BR',
      value2: '',
    });
    const id = store().question.steps[0].id;

    store().updateStep(id, { value: 'DE' });

    const step = store().question.steps[0];
    expect(step.id).toBe(id);
    expect(isFilterStep(step) && step.value).toBe('DE');
  });

  it('pops the last step and rewinds to an earlier one', () => {
    store().setSource(MODEL);
    store().addStep({ kind: 'group', field: 'country' });
    store().addStep({ kind: 'aggregate', metric: 'revenue' });
    store().addStep({ kind: 'sort', ref: 'revenue', dir: 'desc' });

    store().popStep();
    expect(store().question.steps).toHaveLength(2);

    store().truncateAfter(store().question.steps[0].id);
    expect(store().question.steps.map((step) => step.kind)).toEqual(['group']);
  });

  it('removes a step by id', () => {
    store().setSource(MODEL);
    store().addStep({ kind: 'group', field: 'country' });
    store().addStep({ kind: 'aggregate', metric: 'revenue' });

    store().removeStep(store().question.steps[0].id);

    expect(store().question.steps.map((step) => step.kind)).toEqual(['aggregate']);
  });

  it('adds several steps as ONE history entry (a drill is one click)', () => {
    store().setSource(MODEL);
    const before = store().past.length;

    store().addSteps([
      { kind: 'filter', field: 'country', fieldType: 'string', op: '=', value: 'BR', value2: '' },
      { kind: 'filter', field: 'status', fieldType: 'string', op: '=', value: 'paid', value2: '' },
    ]);

    expect(store().question.steps).toHaveLength(2);
    expect(store().past.length).toBe(before + 1);

    store().undo();
    expect(store().question.steps).toHaveLength(0);
  });

  it('is a no-op when nothing actually changes', () => {
    store().setSource(MODEL);
    const past = store().past.length;

    store().setViz('table'); // already the viz
    store().removeStep('nope');
    store().popStep();

    expect(store().past.length).toBe(past);
  });
});

describe('explore store — undo/redo', () => {
  it('walks back and forward through the chain', () => {
    store().setSource(MODEL);
    store().addStep({ kind: 'group', field: 'country' });
    store().addStep({ kind: 'aggregate', metric: 'revenue' });

    store().undo();
    expect(store().question.steps.map((step) => step.kind)).toEqual(['group']);

    store().undo();
    expect(store().question.steps).toEqual([]);

    store().redo();
    expect(store().question.steps.map((step) => step.kind)).toEqual(['group']);

    store().redo();
    expect(store().question.steps.map((step) => step.kind)).toEqual(['group', 'aggregate']);
  });

  it('collapses a coalesced typing run into one undo entry', () => {
    store().setSource(MODEL);
    store().addStep({
      kind: 'filter',
      field: 'country',
      fieldType: 'string',
      op: '=',
      value: '',
      value2: '',
    });
    const id = store().question.steps[0].id;
    const depth = store().past.length;

    for (const value of ['B', 'BR', 'BRA']) {
      store().updateStep(id, { value }, { coalesce: `f${id}` });
    }

    expect(store().past.length).toBe(depth + 1);
    store().undo();
    const step = store().question.steps[0];
    expect(isFilterStep(step) && step.value).toBe('');
  });

  it('starts a new undo entry once the coalescing run ends', () => {
    store().setSource(MODEL);
    store().addStep({
      kind: 'filter',
      field: 'country',
      fieldType: 'string',
      op: '=',
      value: '',
      value2: '',
    });
    const id = store().question.steps[0].id;

    store().updateStep(id, { value: 'B' }, { coalesce: 'run' });
    store().endCoalesce();
    store().updateStep(id, { value: 'BR' }, { coalesce: 'run' });

    store().undo();
    const step = store().question.steps[0];
    expect(isFilterStep(step) && step.value).toBe('B');
  });

  it('a new edit clears the redo stack', () => {
    store().setSource(MODEL);
    store().addStep({ kind: 'group', field: 'country' });
    store().undo();
    expect(store().future).toHaveLength(1);

    store().addStep({ kind: 'group', field: 'status' });

    expect(store().future).toHaveLength(0);
  });

  it('a viz CORRECTION is not history (undo must not ping-pong)', () => {
    store().setSource(MODEL);
    store().addStep({ kind: 'aggregate', metric: 'revenue' });
    store().setViz('kpis');
    const depth = store().past.length;

    // Adding a grouping strands `kpis`; the page corrects it in place.
    store().addStep({ kind: 'group', field: 'country' });
    store().forceViz('table');

    expect(store().past.length).toBe(depth + 1);
    expect(store().question.viz).toBe('table');

    store().undo();
    expect(store().question.steps.map((step) => step.kind)).toEqual(['aggregate']);
    expect(store().question.viz).toBe('kpis');

    store().redo();
    expect(store().question.viz).toBe('table');
  });

  it('hydrate replaces the question without recording history', () => {
    store().setSource(MODEL);
    store().addStep({ kind: 'group', field: 'country' });

    store().hydrate({ ...emptyQuestion(), source: MODEL });

    expect(store().past).toEqual([]);
    expect(store().future).toEqual([]);
    expect(store().question.steps).toEqual([]);
  });
});
