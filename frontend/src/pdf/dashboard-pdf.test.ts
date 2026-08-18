import { describe, expect, it } from 'vitest';
import {
  buildDashboardPdf,
  columnWidths,
  fitImage,
  MAX_TABLE_ROWS,
  type DashboardPdfInput,
  type PdfLabels,
} from './dashboard-pdf';

function asLatin1(bytes: Uint8Array): string {
  let out = '';
  for (const byte of bytes) out += String.fromCharCode(byte);
  return out;
}

const labels: PdfLabels = {
  generatedAt: (when) => `Gerado em ${when}`,
  filters: 'Filtros',
  noFilters: 'Sem filtros aplicados',
  chartFailed: 'Não foi possível desenhar este gráfico',
  noData: 'Sem dados carregados',
  page: (page, total) => `Página ${page} de ${total}`,
  moreRows: (count) => `+${count} linhas não exibidas`,
};

const input = (over: Partial<DashboardPdfInput> = {}): DashboardPdfInput => ({
  name: 'Visão executiva',
  generatedAt: '17 de ago. de 2026 14:32 GMT-3',
  filters: [],
  sections: [],
  labels,
  ...over,
});

/** How many pages the built document declares. */
function pageCount(bytes: Uint8Array): number {
  return asLatin1(bytes).match(/\/Type \/Page /g)?.length ?? 0;
}

describe('pdf/dashboard-pdf — header', () => {
  it('states the dashboard, when it was generated and the active filters', () => {
    const text = asLatin1(
      buildDashboardPdf(
        input({
          filters: [
            { label: 'País', value: 'BR' },
            { label: 'Canal', value: 'Loja' },
          ],
        }),
      ),
    );

    expect(text).toContain('(Visão executiva) Tj');
    expect(text).toContain('Gerado em 17 de ago. de 2026 14:32 GMT-3');
    expect(text).toContain('País = BR');
    expect(text).toContain('Canal = Loja');
  });

  it('says so explicitly when nothing is filtered', () => {
    expect(asLatin1(buildDashboardPdf(input()))).toContain('Sem filtros aplicados');
  });

  it('numbers every page in the footer', () => {
    const bytes = buildDashboardPdf(
      input({
        sections: [
          { title: 'Vendas', widgets: [] },
          { title: 'Estoque', widgets: [] },
        ],
      }),
    );
    const text = asLatin1(bytes);

    expect(pageCount(bytes)).toBe(2);
    expect(text).toContain('(Página 1 de 2) Tj');
    expect(text).toContain('(Página 2 de 2) Tj');
  });
});

describe('pdf/dashboard-pdf — sections and widgets', () => {
  it('starts each tab on its own page and titles it', () => {
    const bytes = buildDashboardPdf(
      input({
        sections: [
          { title: 'Receita', widgets: [{ name: 'A', table: { headers: ['x'], rows: [['1']] } }] },
          { title: 'Custos', widgets: [{ name: 'B', table: { headers: ['y'], rows: [['2']] } }] },
          { title: 'Metas', widgets: [{ name: 'C', table: { headers: ['z'], rows: [['3']] } }] },
        ],
      }),
    );
    const text = asLatin1(bytes);

    expect(pageCount(bytes)).toBe(3);
    for (const title of ['Receita', 'Custos', 'Metas']) {
      expect(text).toContain(`(${title}) Tj`);
    }
  });

  it('writes table cells as REAL TEXT, accents included', () => {
    const text = asLatin1(
      buildDashboardPdf(
        input({
          sections: [
            {
              title: null,
              widgets: [
                {
                  name: 'Receita por país',
                  table: {
                    headers: ['País', 'Receita'],
                    rows: [
                      ['Brasil', 1234.5],
                      ['España', 987],
                    ],
                  },
                },
              ],
            },
          ],
        }),
      ),
    );

    expect(text).toContain('(Receita por país) Tj');
    expect(text).toContain('(País) Tj');
    expect(text).toContain('(Brasil) Tj');
    expect(text).toContain('(España) Tj');
    expect(text).toContain('(1234.5) Tj');
  });

  it('paginates a long table and repeats the header row on every page', () => {
    const rows = Array.from({ length: 120 }, (_, i) => [`linha ${i}`, i]);
    const bytes = buildDashboardPdf(
      input({
        sections: [
          { title: null, widgets: [{ name: 'Longa', table: { headers: ['Rótulo', 'Valor'], rows } }] },
        ],
      }),
    );
    const text = asLatin1(bytes);

    expect(pageCount(bytes)).toBeGreaterThan(1);
    // One occurrence per page: the header is redrawn after every break.
    expect((text.match(/\(Rótulo\) Tj/g) ?? []).length).toBe(pageCount(bytes));
    expect(text).toContain('(linha 0) Tj');
    expect(text).toContain('(linha 119) Tj');
  });

  it('caps very long tables and says how many rows it left out', () => {
    const rows = Array.from({ length: MAX_TABLE_ROWS + 7 }, (_, i) => [`r${i}`]);
    const text = asLatin1(
      buildDashboardPdf(
        input({
          sections: [{ title: null, widgets: [{ name: 'Enorme', table: { headers: ['c'], rows } }] }],
        }),
      ),
    );

    expect(text).toContain('+7 linhas não exibidas');
    expect(text).not.toContain(`(r${MAX_TABLE_ROWS + 1}) Tj`);
  });

  it('draws a placeholder for a chart that could not be rasterized', () => {
    const text = asLatin1(
      buildDashboardPdf(
        input({
          sections: [{ title: null, widgets: [{ name: 'Quebrado', chartFailed: true, table: null }] }],
        }),
      ),
    );

    expect(text).toContain('(Quebrado) Tj');
    expect(text).toContain('Não foi possível desenhar este gráfico');
    // A broken chart never costs the rest of the document.
    expect(text.trimEnd().endsWith('%%EOF')).toBe(true);
  });

  it('falls back to the table when the chart failed but data exists', () => {
    const text = asLatin1(
      buildDashboardPdf(
        input({
          sections: [
            {
              title: null,
              widgets: [
                { name: 'Meio', chartFailed: true, table: { headers: ['a'], rows: [['dado']] } },
              ],
            },
          ],
        }),
      ),
    );

    expect(text).toContain('Não foi possível desenhar este gráfico');
    expect(text).toContain('(dado) Tj');
  });

  it('embeds a chart image and then skips its table', () => {
    const text = asLatin1(
      buildDashboardPdf(
        input({
          sections: [
            {
              title: null,
              widgets: [
                {
                  name: 'Gráfico',
                  image: { rgb: new Uint8Array(4 * 3).fill(120), width: 2, height: 2 },
                  table: { headers: ['a'], rows: [['nao-desenhado']] },
                },
              ],
            },
          ],
        }),
      ),
    );

    expect(text).toContain('/Subtype /Image');
    expect(text).toContain('/Im0 Do');
    expect(text).not.toContain('(nao-desenhado) Tj');
  });

  it('reports an empty section instead of a blank page', () => {
    expect(asLatin1(buildDashboardPdf(input({ sections: [{ title: 'Vazia', widgets: [] }] })))).toContain(
      'Sem dados carregados',
    );
  });
});

describe('pdf/dashboard-pdf — geometry helpers', () => {
  it('fills the available width exactly, whatever the content asks for', () => {
    const widths = columnWidths(['a', 'bbbbbbbbbbbbbbbbbbbb'], [['1', '2']], 2, 500);

    expect(widths).toHaveLength(2);
    expect(widths.reduce((sum, w) => sum + w, 0)).toBeCloseTo(500, 5);
    expect(widths[1]).toBeGreaterThan(widths[0]);
  });

  it('scales images into the box, keeping the aspect ratio', () => {
    expect(fitImage({ rgb: new Uint8Array(), width: 800, height: 400 }, 400)).toEqual({
      width: 400,
      height: 200,
    });

    const tall = fitImage({ rgb: new Uint8Array(), width: 400, height: 1200 }, 400, 300);
    expect(tall.height).toBe(300);
    expect(tall.width).toBeCloseTo(100, 5);
  });
});
