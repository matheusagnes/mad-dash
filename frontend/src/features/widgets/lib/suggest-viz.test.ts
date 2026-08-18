import { describe, expect, it } from 'vitest';
import type { ResultColumn } from '../types';
import { suggestViz } from './suggest-viz';

const columns: ResultColumn[] = [
  { name: 'country', type: 'string' },
  { name: 'order_date', type: 'date' },
  { name: 'created_at', type: 'datetime' },
  { name: 'total', type: 'number' },
  { name: 'buyers', type: 'number' },
];

describe('suggestViz (field-signature table)', () => {
  it('nothing mapped → no suggestion', () => {
    expect(suggestViz({ labelCol: null, valueCols: [] }, columns)).toBeNull();
  });

  it('metrics only → kpis', () => {
    expect(suggestViz({ labelCol: null, valueCols: ['total'] }, columns)).toBe('kpis');
    expect(suggestViz({ labelCol: null, valueCols: ['total', 'buyers'] }, columns)).toBe('kpis');
  });

  it('date dimension + metrics → line (time series)', () => {
    expect(suggestViz({ labelCol: 'order_date', valueCols: ['total'] }, columns)).toBe('line');
    expect(suggestViz({ labelCol: 'created_at', valueCols: ['total', 'buyers'] }, columns)).toBe(
      'line',
    );
  });

  it('categorical dimension + 1 metric → bar', () => {
    expect(suggestViz({ labelCol: 'country', valueCols: ['total'] }, columns)).toBe('bar');
  });

  it('categorical dimension + 2+ metrics → bars', () => {
    expect(suggestViz({ labelCol: 'country', valueCols: ['total', 'buyers'] }, columns)).toBe(
      'bars',
    );
  });

  it('dimension without metrics → table', () => {
    expect(suggestViz({ labelCol: 'country', valueCols: [] }, columns)).toBe('table');
  });
});
