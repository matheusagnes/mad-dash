// The client-side CSV preview reader. It is not the authority (the server
// re-parses everything), so what matters here is that it never LIES about a
// file it cannot fully read and that its table-name suggestion is always one
// the server would accept.
import { describe, expect, it } from 'vitest';
import { isValidTableName, previewCsv, sniffDelimiter, tableNameFrom } from './preview';

/** A File that behaves like a browser upload in the node/jsdom runtime. */
function csvFile(contents: string, name = 'data.csv'): File {
  return new File([contents], name, { type: 'text/csv' });
}

describe('sniffDelimiter', () => {
  it('picks the separator that yields the most fields', () => {
    expect(sniffDelimiter('a,b,c')).toBe(',');
    expect(sniffDelimiter('a;b;c')).toBe(';');
    expect(sniffDelimiter('a\tb\tc')).toBe('\t');
  });

  it('does not count separators inside quotes', () => {
    expect(sniffDelimiter('"Smith, John, Jr";total')).toBe(';');
  });

  it('falls back to a comma for a single-column file', () => {
    expect(sniffDelimiter('just_one')).toBe(',');
  });
});

describe('previewCsv', () => {
  it('reads the header and the data rows', async () => {
    const preview = await previewCsv(csvFile('id,name\n1,Ana\n2,Bruno\n'));

    expect(preview.delimiter).toBe(',');
    expect(preview.headers).toEqual(['id', 'name']);
    expect(preview.rows).toEqual([
      ['1', 'Ana'],
      ['2', 'Bruno'],
    ]);
    expect(preview.partial).toBe(false);
  });

  it('keeps quoted separators and newlines inside one field', async () => {
    const preview = await previewCsv(csvFile('a;b\n"um; dois";"linha\numa"\n'));

    expect(preview.delimiter).toBe(';');
    expect(preview.rows[0]).toEqual(['um; dois', 'linha\numa']);
  });

  it('unescapes doubled quotes', async () => {
    const preview = await previewCsv(csvFile('a\n"say ""hi"""\n'));

    expect(preview.rows[0]).toEqual(['say "hi"']);
  });

  it('skips blank lines rather than emitting empty rows', async () => {
    const preview = await previewCsv(csvFile('a,b\n1,2\n\n3,4\n'));

    expect(preview.rows).toEqual([
      ['1', '2'],
      ['3', '4'],
    ]);
  });

  it('caps the sample at 20 data rows', async () => {
    const body = Array.from({ length: 50 }, (_, i) => `${i}`).join('\n');
    const preview = await previewCsv(csvFile(`n\n${body}\n`));

    expect(preview.rows).toHaveLength(20);
  });

  it('survives a file with only a header', async () => {
    const preview = await previewCsv(csvFile('a,b\n'));

    expect(preview.headers).toEqual(['a', 'b']);
    expect(preview.rows).toEqual([]);
  });
});

describe('tableNameFrom', () => {
  it('turns a human filename into a valid identifier', () => {
    expect(tableNameFrom('Vendas 2025 (final).csv')).toBe('vendas_2025_final');
    expect(tableNameFrom('Relatório-Março.CSV')).toBe('relatorio_marco');
  });

  it('never suggests a name the server would reject', () => {
    for (const name of [
      '2025.csv',
      '  .csv',
      '!!!.csv',
      `${'x'.repeat(80)}.csv`,
      'sqlite_master.csv',
      'mat_sales.csv',
      'rollup_sales.xlsx',
    ]) {
      expect(isValidTableName(tableNameFrom(name))).toBe(true);
    }
  });
});

describe('isValidTableName', () => {
  it('mirrors the server rule', () => {
    expect(isValidTableName('sales_2025')).toBe(true);
    expect(isValidTableName('Sales')).toBe(false);
    expect(isValidTableName('sales report')).toBe(false);
    expect(isValidTableName('')).toBe(false);
    expect(isValidTableName('x'.repeat(41))).toBe(false);
    // SQLite reserves the prefix for its own catalog.
    expect(isValidTableName('sqlite_master')).toBe(false);
    expect(isValidTableName('mat_sales')).toBe(false);
    expect(isValidTableName('rollup_sales')).toBe(false);
  });
});
