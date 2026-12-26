import { describe, expect, it } from 'vitest';
import { propertiesOf } from './regions';

const file = (...properties: Array<Record<string, unknown> | null>) =>
  JSON.stringify({
    type: 'FeatureCollection',
    features: properties.map((one) => ({ type: 'Feature', properties: one, geometry: null })),
  });

describe('propertiesOf', () => {
  it('offers the names first, and only what every place has', () => {
    const got = propertiesOf(
      file(
        { id: 1, zone: 'North', name: 'A', note: 'x', shape: {} },
        { id: 2, zone: 'North', name: 'B', note: ' ', shape: {} },
      ),
    );
    expect(got).toEqual([
      { name: 'name', example: 'A' },
      { name: 'zone', example: 'North' },
      { name: 'id', example: '1' },
    ]);
  });
  it('says that a file is not a map', () => {
    for (const content of [
      '',
      '<svg>',
      'null',
      '[]',
      '{"type":"Feature"}',
      '{"type":"FeatureCollection"}',
    ])
      expect(propertiesOf(content)).toBeNull();
    expect(propertiesOf(file(null))).toEqual([]);
  });
});
