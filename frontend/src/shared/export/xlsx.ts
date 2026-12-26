// Minimal XLSX writer, 100% client-side (no SheetJS): an .xlsx is a zip of
// XMLs — fflate (MIT, ~8KB) zips; here we generate only the mandatory parts.
// Strings become inline strings (no sharedStrings needed); numbers become real
// numeric cells (Excel sums/filters/charts them directly). Bold header row.

import { zipSync, strToU8 } from 'fflate';
import type { Cell } from '../blocks/blockToRows';
import type { BlockFormat } from '../blocks/types';

const XML_HEAD = '<?xml version="1.0" encoding="UTF-8" standalone="yes"?>\n';

function esc(s: string): string {
  return s
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;');
}

/** A1-style column name (0-based → "A", 25 → "Z", 26 → "AA"). */
function colRef(i: number): string {
  let n = i + 1;
  let out = '';
  while (n > 0) {
    const r = (n - 1) % 26;
    out = String.fromCharCode(65 + r) + out;
    n = Math.floor((n - 1) / 26);
  }
  return out;
}

function cellXml(v: Cell, ref: string, styleId: number): string {
  if (typeof v === 'number' && Number.isFinite(v)) {
    return `<c r="${ref}" s="${styleId}"><v>${v}</v></c>`;
  }
  const s = String(v ?? '');
  if (s === '') return `<c r="${ref}" s="${styleId}"/>`;
  return `<c r="${ref}" s="${styleId}" t="inlineStr"><is><t xml:space="preserve">${esc(s)}</t></is></c>`;
}

const literal = (text = '') => (text ? `"${text.replaceAll('"', '')}"` : '');

/**
 * How Excel shows a number. It is written in one way for everybody, and Excel changes the comma
 * and the point to the ones of who opens the file.
 */
export function numberFormat(f: BlockFormat | undefined): string {
  const decimals = (otherwise = 0) => {
    const n = f?.decimals ?? otherwise;
    return n > 0 ? `.${'0'.repeat(n)}` : '';
  };
  let digits = '';
  if (f?.kind === 'percent') digits = `0${decimals()}%`;
  else if (f?.kind === 'number') digits = `#,##0${decimals()}`;
  else if (f?.kind === 'currency' && !f.currency) digits = `#,##0${decimals()}`;
  else if (f?.kind === 'currency') {
    const sign = { BRL: 'R$', USD: 'US$', EUR: '€' }[f.currency!] ?? f.currency;
    digits = `${literal(sign)} #,##0${decimals(2)}`;
  }
  if (!f?.prefix && !f?.suffix) return digits;
  return `${literal(f.prefix)}${digits || 'General'}${literal(f.suffix)}`;
}

/** The styles of the numbers, after the plain one and the one of the header. */
class Styles {
  readonly formats: string[] = [];

  of(format: BlockFormat | undefined): number {
    // The numbers of a duration or of cents are not the ones that Excel would show with it.
    if (format?.kind === 'duration' || format?.scale !== undefined) return 0;
    const text = numberFormat(format);
    if (text === '') return 0;
    if (!this.formats.includes(text)) this.formats.push(text);
    return this.formats.indexOf(text) + 2;
  }

  xml(): string {
    const formats = this.formats
      .map((text, i) => `<numFmt numFmtId="${164 + i}" formatCode="${esc(text)}"/>`)
      .join('');
    const cells = this.formats
      .map((_, i) => `<xf xfId="0" fontId="0" numFmtId="${164 + i}" applyNumberFormat="1"/>`)
      .join('');
    return (
      XML_HEAD +
      '<styleSheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">' +
      (formats && `<numFmts count="${this.formats.length}">${formats}</numFmts>`) +
      '<fonts count="2"><font><sz val="11"/><name val="Calibri"/></font><font><b/><sz val="11"/><name val="Calibri"/></font></fonts>' +
      '<fills count="1"><fill><patternFill patternType="none"/></fill></fills>' +
      '<borders count="1"><border/></borders>' +
      '<cellStyleXfs count="1"><xf/></cellStyleXfs>' +
      `<cellXfs count="${2 + this.formats.length}"><xf xfId="0" fontId="0"/><xf xfId="0" fontId="1" applyFont="1"/>${cells}</cellXfs>` +
      '</styleSheet>'
    );
  }
}

function sheetXml({ headers, rows, formats }: XlsxSheet, styles: Styles): string {
  const looks = (formats ?? []).map((format) => styles.of(format));
  const all: Cell[][] = headers.some((h) => h !== '') ? [headers, ...rows] : rows;
  const hasHeader = all !== rows;
  const nCols = Math.max(...all.map((r) => r.length), 1);

  // Widths: character peak per column (cap 60).
  const widths = Array.from({ length: nCols }, (_, c) => {
    let w = 8;
    for (const r of all) {
      const len = String(r[c] ?? '').length + 2;
      if (len > w) w = Math.min(60, len);
    }
    return w;
  });

  const cols = widths
    .map((w, i) => `<col min="${i + 1}" max="${i + 1}" width="${w}" customWidth="1"/>`)
    .join('');

  const body = all
    .map((r, ri) => {
      const cells = r
        .map((v, ci) => cellXml(
            v,
            `${colRef(ci)}${ri + 1}`,
            hasHeader && ri === 0 ? 1 : typeof v === 'number' ? (looks[ci] ?? 0) : 0,
          ))
        .join('');
      return `<row r="${ri + 1}">${cells}</row>`;
    })
    .join('');

  return (
    XML_HEAD +
    '<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">' +
    `<cols>${cols}</cols><sheetData>${body}</sheetData></worksheet>`
  );
}

export interface XlsxSheet {
  name: string;
  headers: string[];
  rows: Cell[][];
  /** Of the numbers of each column. */
  formats?: Array<BlockFormat | undefined>;
}

/** Build the .xlsx binary (one worksheet per sheet). */
export function buildXlsx(sheets: XlsxSheet[]): Uint8Array {
  const safe = (name: string, i: number) =>
    (name.replace(/[\\/?*[\]:]/g, ' ').trim() || `Data ${i + 1}`).slice(0, 31);

  const styles = new Styles();
  const files: Record<string, Uint8Array> = {
    '[Content_Types].xml': strToU8(
      XML_HEAD +
        '<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">' +
        '<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>' +
        '<Default Extension="xml" ContentType="application/xml"/>' +
        '<Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/>' +
        '<Override PartName="/xl/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.styles+xml"/>' +
        sheets
          .map(
            (_, i) =>
              `<Override PartName="/xl/worksheets/sheet${i + 1}.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>`,
          )
          .join('') +
        '</Types>',
    ),
    '_rels/.rels': strToU8(
      XML_HEAD +
        '<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">' +
        '<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/>' +
        '</Relationships>',
    ),
    'xl/workbook.xml': strToU8(
      XML_HEAD +
        '<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">' +
        '<sheets>' +
        sheets
          .map((s, i) => `<sheet name="${esc(safe(s.name, i))}" sheetId="${i + 1}" r:id="rId${i + 1}"/>`)
          .join('') +
        '</sheets></workbook>',
    ),
    'xl/_rels/workbook.xml.rels': strToU8(
      XML_HEAD +
        '<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">' +
        sheets
          .map(
            (_, i) =>
              `<Relationship Id="rId${i + 1}" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet${i + 1}.xml"/>`,
          )
          .join('') +
        `<Relationship Id="rId${sheets.length + 1}" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/>` +
        '</Relationships>',
    ),
  };
  sheets.forEach((s, i) => {
    files[`xl/worksheets/sheet${i + 1}.xml`] = strToU8(sheetXml(s, styles));
  });
  files['xl/styles.xml'] = strToU8(styles.xml());

  return zipSync(files);
}

/** Trigger the .xlsx download in the browser. */
export function downloadXlsx(filename: string, sheets: XlsxSheet[]): void {
  const data = buildXlsx(sheets);
  const ab = new ArrayBuffer(data.byteLength);
  new Uint8Array(ab).set(data);
  const blob = new Blob([ab], {
    type: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet',
  });
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = filename.endsWith('.xlsx') ? filename : `${filename}.xlsx`;
  document.body.appendChild(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 4000);
}
