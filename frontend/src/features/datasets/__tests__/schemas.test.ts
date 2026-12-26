/**
 * Zod mirror of backend/engine/model — the messages are produced
 * through a key-echoing translator stub so assertions read as i18n keys.
 */
import type { TFunction } from 'i18next';
import { describe, expect, it } from 'vitest';
import { datasetDefinitionSchema, sqlDatasetDefinitionSchema } from '../schemas';
import type { FieldSemantics } from '../types';
import { makeDefinition, makeSqlDefinition } from './fixtures';

const t = ((key: string) => key) as unknown as TFunction<'models'>;
const schema = datasetDefinitionSchema(t);
const sqlSchema = sqlDatasetDefinitionSchema(t, 'mysql');

function messages(definition: unknown): string[] {
  const result = schema.safeParse(definition);
  return result.success ? [] : result.error.issues.map((issue) => issue.message);
}

function sqlMessages(definition: unknown): string[] {
  const result = sqlSchema.safeParse(definition);
  return result.success ? [] : result.error.issues.map((issue) => issue.message);
}

it('accepts the server-normalized absent schema and canonical metric conditions', () => {
  const definition = makeDefinition();
  definition.tables = definition.tables.map((table) => ({ ...table, schema: null }));
  definition.metrics = [
    { ...definition.metrics[0], filter: [{ field: 'country', op: 'in', value: ['BR', 'US'] }] },
  ];
  expect(messages(definition)).toEqual([]);
});

/**
 * The canonical definition with display semantics bolted onto one field.
 * `total` is the number field, `country` the string one — everything else
 * (metric refs, joins) stays valid so only the pairing rule is under test.
 */
function withSemantics(name: 'total' | 'country', semantics: FieldSemantics) {
  const base = makeDefinition();
  return makeDefinition({
    fields: base.fields.map((field) => (field.name === name ? { ...field, ...semantics } : field)),
  });
}

function withSqlSemantics(name: 'total' | 'country', semantics: FieldSemantics) {
  const base = makeSqlDefinition();
  return makeSqlDefinition({
    fields: base.fields.map((field) => (field.name === name ? { ...field, ...semantics } : field)),
  });
}

describe('datasetDefinitionSchema', () => {
  it('accepts a well-formed definition', () => {
    expect(schema.safeParse(makeDefinition()).success).toBe(true);
  });

  it('rejects identifiers that do not match ^[A-Za-z_][A-Za-z0-9_]*$', () => {
    const definition = makeDefinition();
    const first = definition.tables[0];
    if (first) first.alias = '1orders';
    expect(messages(definition)).toContain('validation.identifier');

    const badField = makeDefinition({
      fields: [
        { name: 'order-total', label: 'Total', type: 'number', table: 'orders', column: 'total' },
      ],
    });
    expect(messages(badField)).toContain('validation.identifier');
  });

  it('rejects joins referencing undeclared aliases', () => {
    const definition = makeDefinition({
      joins: [
        {
          left: 'orders',
          right: 'ghost',
          type: 'left',
          on: [{ left: 'customer_id', right: 'id' }],
        },
      ],
    });
    expect(messages(definition)).toContain('validation.unknownAlias');
  });

  it("rejects avg over '*' (the star pseudo-field is count-only)", () => {
    const definition = makeDefinition({
      metrics: [{ name: 'broken', label: 'Broken', agg: 'avg', field: '*' }],
    });
    expect(messages(definition)).toContain('validation.starOnlyCount');
  });

  it("accepts count over '*'", () => {
    const definition = makeDefinition({
      metrics: [{ name: 'rows', label: 'Rows', agg: 'count', field: '*' }],
    });
    expect(schema.safeParse(definition).success).toBe(true);
  });

  it('flags tables unreachable from the primary through the join graph', () => {
    const definition = makeDefinition({ joins: [] });
    expect(messages(definition)).toContain('validation.unjoinedTables');
  });

  it('rejects metrics referencing unknown fields and duplicate names', () => {
    const unknownField = makeDefinition({
      metrics: [{ name: 'broken', label: 'Broken', agg: 'sum', field: 'ghost' }],
    });
    expect(messages(unknownField)).toContain('validation.metricFieldUnknown');

    const duplicated = makeDefinition({
      metrics: [
        { name: 'revenue', label: 'A', agg: 'sum', field: 'total' },
        { name: 'revenue', label: 'B', agg: 'avg', field: 'total' },
      ],
    });
    expect(messages(duplicated)).toContain('validation.duplicateMetric');
  });
});

describe('field display semantics (client mirror of the pairing rules)', () => {
  it('accepts a definition whose fields declare neither key', () => {
    expect(schema.safeParse(makeDefinition()).success).toBe(true);
  });

  it('accepts the numeric semantic types on number fields', () => {
    for (const semanticType of ['currency', 'percent', 'quantity'] as const) {
      expect(schema.safeParse(withSemantics('total', { semanticType })).success).toBe(true);
    }
    expect(
      schema.safeParse(
        withSemantics('total', { semanticType: 'currency', formatOptions: { currency: 'BRL' } }),
      ).success,
    ).toBe(true);
  });

  it('accepts the textual semantic types on string fields', () => {
    for (const semanticType of ['country', 'url', 'email', 'identifier'] as const) {
      expect(schema.safeParse(withSemantics('country', { semanticType })).success).toBe(true);
    }
  });

  it('rejects a numeric semantic type on a non-number field', () => {
    expect(messages(withSemantics('country', { semanticType: 'currency' }))).toContain(
      'validation.semanticTypeNumberOnly',
    );
  });

  it('rejects a textual semantic type on a non-string field', () => {
    expect(messages(withSemantics('total', { semanticType: 'email' }))).toContain(
      'validation.semanticTypeStringOnly',
    );
  });

  it('rejects formatOptions without a semantic type', () => {
    expect(messages(withSemantics('total', { formatOptions: { decimals: 2 } }))).toContain(
      'validation.formatOptionsNeedSemanticType',
    );
  });

  it('rejects formatOptions on a textual semantic type', () => {
    expect(
      messages(withSemantics('country', { semanticType: 'url', formatOptions: { decimals: 2 } })),
    ).toContain('validation.formatOptionsNumericOnly');
  });

  it('rejects a currency outside the currency semantic type', () => {
    expect(
      messages(
        withSemantics('total', { semanticType: 'percent', formatOptions: { currency: 'USD' } }),
      ),
    ).toContain('validation.currencyNeedsCurrencyType');
  });

  it('rejects out-of-range decimals', () => {
    expect(
      schema.safeParse(
        withSemantics('total', { semanticType: 'quantity', formatOptions: { decimals: 7 } }),
      ).success,
    ).toBe(false);
  });

  it('applies the same rules to calculated fields', () => {
    const ok = makeDefinition({
      fields: [
        ...makeDefinition().fields,
        {
          name: 'double_total',
          label: 'Double',
          type: 'number',
          expression: 'total * 2',
          semanticType: 'currency',
          formatOptions: { currency: 'EUR', compact: true },
        },
      ],
    });
    expect(schema.safeParse(ok).success).toBe(true);

    const bad = makeDefinition({
      fields: [
        ...makeDefinition().fields,
        {
          name: 'upper_country',
          label: 'Country',
          type: 'string',
          expression: 'upper(country)',
          semanticType: 'percent',
        },
      ],
    });
    expect(messages(bad)).toContain('validation.semanticTypeNumberOnly');
  });

  it('applies the same rules to sql-mode fields', () => {
    expect(
      sqlSchema.safeParse(
        withSqlSemantics('total', { semanticType: 'currency', formatOptions: { currency: 'BRL' } }),
      ).success,
    ).toBe(true);
    expect(
      sqlSchema.safeParse(withSqlSemantics('country', { semanticType: 'country' })).success,
    ).toBe(true);

    expect(sqlMessages(withSqlSemantics('total', { semanticType: 'country' }))).toContain(
      'validation.semanticTypeStringOnly',
    );
    expect(sqlMessages(withSqlSemantics('country', { semanticType: 'quantity' }))).toContain(
      'validation.semanticTypeNumberOnly',
    );
    expect(
      sqlMessages(
        withSqlSemantics('country', { semanticType: 'email', formatOptions: { compact: true } }),
      ),
    ).toContain('validation.formatOptionsNumericOnly');
    expect(sqlMessages(withSqlSemantics('total', { formatOptions: { compact: true } }))).toContain(
      'validation.formatOptionsNeedSemanticType',
    );
    expect(
      sqlMessages(
        withSqlSemantics('total', { semanticType: 'quantity', formatOptions: { currency: 'BRL' } }),
      ),
    ).toContain('validation.currencyNeedsCurrencyType');
  });
});

describe('sqlDatasetDefinitionSchema', () => {
  it('accepts a well-formed sql definition', () => {
    expect(sqlSchema.safeParse(makeSqlDefinition()).success).toBe(true);
  });

  it('rejects an undeclared placeholder (client mirror of details.undeclared)', () => {
    const definition = makeSqlDefinition({ params: [] });
    expect(sqlMessages(definition)).toContain('validation.paramUndeclared');
  });

  it('rejects a declared-but-unused param (client mirror of details.missing)', () => {
    const definition = makeSqlDefinition({
      params: [
        { name: 'country', type: 'string' },
        { name: 'status', type: 'string' },
      ],
    });
    expect(sqlMessages(definition)).toContain('validation.paramUnused');
  });

  it('ignores placeholder look-alikes inside string literals and casts', () => {
    const definition = makeSqlDefinition({
      sql: "SELECT country, ':not_a_param' AS total_label, count(*) AS total FROM customers WHERE country = :country GROUP BY country",
    });
    expect(sqlSchema.safeParse(definition).success).toBe(true);
  });

  it('requires non-empty sql and at least one field', () => {
    expect(sqlMessages(makeSqlDefinition({ sql: '   ', params: [] }))).toContain(
      'validation.sqlRequired',
    );
    expect(sqlMessages(makeSqlDefinition({ fields: [], metrics: [] }))).toContain(
      'validation.sqlFieldsRequired',
    );
  });

  it('rejects invalid and duplicated param names', () => {
    const bad = makeSqlDefinition({
      sql: 'SELECT country, count(*) AS total FROM customers GROUP BY country',
      params: [{ name: '1bad', type: 'string' }],
    });
    expect(sqlMessages(bad)).toContain('validation.identifier');

    const duplicated = makeSqlDefinition({
      params: [
        { name: 'country', type: 'string' },
        { name: 'country', type: 'number' },
      ],
    });
    expect(sqlMessages(duplicated)).toContain('validation.duplicateParam');
  });

  it('shares the metric rules: unknown field refs and calculated fields', () => {
    const unknown = makeSqlDefinition({
      metrics: [{ name: 'broken', label: 'Broken', agg: 'sum', field: 'ghost' }],
    });
    expect(sqlMessages(unknown)).toContain('validation.metricFieldUnknown');

    const withCalculated = makeSqlDefinition({
      fields: [
        { name: 'total', label: 'Total', type: 'number', column: 'total' },
        { name: 'double_total', label: 'Double', type: 'number', expression: 'total * 2' },
      ],
      metrics: [{ name: 'sum_double', label: 'Sum double', agg: 'sum', field: 'double_total' }],
    });
    expect(sqlSchema.safeParse(withCalculated).success).toBe(true);
  });
});
