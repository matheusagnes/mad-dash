// @vitest-environment jsdom
// (buildCsv/exportFileName are pure, but downloadCsv drives a real anchor +
// Blob — the repo convention puts *.test.ts on node, so this file opts in.)
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { buildCsv, downloadCsv } from './csv';
import { exportFileName } from './filename';

describe('buildCsv', () => {
  it('writes a header row and CRLF-terminated records', () => {
    expect(buildCsv(['a', 'b'], [['1', '2']])).toBe('a,b\r\n1,2\r\n');
  });

  it('omits an all-empty header row (chart exports have unlabeled keys)', () => {
    expect(buildCsv(['', ''], [['BR', 10]])).toBe('BR,10\r\n');
  });

  it('quotes fields containing the delimiter, quotes or newlines', () => {
    const csv = buildCsv(['x'], [['a,b'], ['say "hi"'], ['line1\nline2'], ['plain']]);
    expect(csv).toBe('x\r\n"a,b"\r\n"say ""hi"""\r\n"line1\nline2"\r\n' + 'plain\r\n');
  });

  it('doubles embedded quotes rather than escaping them', () => {
    expect(buildCsv([''], [['he said "no"']])).toBe('"he said ""no"""\r\n');
  });

  it('keeps numbers unquoted and locale-free', () => {
    expect(buildCsv([''], [[1234.5]])).toBe('1234.5\r\n');
  });

  it('honours a custom delimiter for quoting decisions', () => {
    // With ';' a comma is ordinary content and needs no quoting.
    expect(buildCsv(['a'], [['x,y']], ';')).toBe('a\r\nx,y\r\n');
    expect(buildCsv(['a'], [['x;y']], ';')).toBe('a\r\n"x;y"\r\n');
  });

  it('renders an empty table as nothing but the header', () => {
    expect(buildCsv(['a'], [])).toBe('a\r\n');
  });
});

describe('downloadCsv', () => {
  let blobs: Blob[] = [];
  let anchor: HTMLAnchorElement;

  beforeEach(() => {
    blobs = [];
    anchor = document.createElement('a');
    anchor.click = vi.fn();
    vi.spyOn(document, 'createElement').mockImplementation(((tag: string) =>
      tag === 'a' ? anchor : document.createElement.bind(document)(tag)) as never);
    vi.stubGlobal('URL', {
      ...URL,
      createObjectURL: (blob: Blob) => {
        blobs.push(blob);
        return 'blob:mock';
      },
      revokeObjectURL: () => {},
    });
  });

  afterEach(() => {
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  });

  it('emits a UTF-8 BOM so Excel detects the encoding', async () => {
    downloadCsv('report.csv', ['a'], [['á']]);

    // Blob.text() performs a UTF-8 DECODE, which strips a leading BOM per
    // spec — the raw bytes are the only place it is observable.
    const bytes = new Uint8Array(await blobs[0].arrayBuffer());
    expect([bytes[0], bytes[1], bytes[2]]).toEqual([0xef, 0xbb, 0xbf]);
    expect(blobs[0].type).toBe('text/csv;charset=utf-8');
    // …and the decoded payload is exactly the CSV, accents intact.
    expect(await blobs[0].text()).toBe('a\r\ná\r\n');
  });

  it('appends the .csv extension only when missing', () => {
    downloadCsv('report', ['a'], [['1']]);
    expect(anchor.download).toBe('report.csv');

    downloadCsv('other.csv', ['a'], [['1']]);
    expect(anchor.download).toBe('other.csv');
  });

  it('triggers the download and cleans the anchor up', () => {
    downloadCsv('report.csv', ['a'], [['1']]);
    expect(anchor.click).toHaveBeenCalledOnce();
    expect(anchor.isConnected).toBe(false);
  });
});

describe('exportFileName', () => {
  const date = new Date(2026, 7, 16); // local time — August 16th 2026

  it('joins a slug with the local calendar date', () => {
    expect(exportFileName('Revenue by country', date)).toBe('Revenue-by-country-2026-08-16');
  });

  it('strips path and reserved characters', () => {
    expect(exportFileName('a/b:c*d?e"f<g>h|i', date)).toBe('a-b-c-d-e-f-g-h-i-2026-08-16');
  });

  it('keeps accents (readable and filesystem-safe)', () => {
    expect(exportFileName('Faturamento mensal', date)).toBe('Faturamento-mensal-2026-08-16');
    expect(exportFileName('Ação', date)).toBe('Ação-2026-08-16');
  });

  it('falls back to "widget" when nothing usable survives', () => {
    expect(exportFileName('///', date)).toBe('widget-2026-08-16');
    expect(exportFileName('', date)).toBe('widget-2026-08-16');
  });

  it('trims dangling separators and clamps very long names', () => {
    expect(exportFileName('  spaced  ', date)).toBe('spaced-2026-08-16');
    expect(exportFileName('x'.repeat(200), date)).toBe(`${'x'.repeat(80)}-2026-08-16`);
  });

  it('zero-pads month and day', () => {
    expect(exportFileName('w', new Date(2026, 0, 5))).toBe('w-2026-01-05');
  });
});
