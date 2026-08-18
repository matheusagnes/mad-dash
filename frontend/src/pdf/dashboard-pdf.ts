// Dashboard → PDF document composition. Pure: it takes finished data (rows,
// already-decoded rasters, already-formatted strings) and returns bytes, so it
// runs in a test without a DOM and never has to know whether the caller is the
// studio or the public page.
//
// What the document is:
//   page 1   header — dashboard name, when it was generated (in the reader's
//            timezone) and the FILTER VALUES that produced these numbers. A
//            dashboard export without its filters is a lie waiting to be
//            forwarded, so they are on the first page, not in a footnote.
//   then     one section per tab, each starting on its own page, each widget
//            drawn as its chart image when one was captured, and as a REAL
//            TEXT table otherwise. Tables paginate with a repeated header row
//            and never split a row across pages.
//   footer   dashboard name · page x of y, on every page.
//
// Charts are pictures and tables are text on purpose: a rasterized table stops
// being selectable, searchable and accessible the moment it is exported, which
// is precisely when people need to copy a number out of it.

import { A4_LANDSCAPE, PdfWriter, type PdfImageData, type PdfPageSize } from './writer';
import { textWidth, truncateToWidth, wrapText } from './text';

export type PdfCell = string | number;

export interface PdfTable {
  headers: string[];
  rows: PdfCell[][];
}

export interface PdfWidget {
  name: string;
  /** Rasterized chart, when the caller captured one. */
  image?: PdfImageData | null;
  /** A chart existed but could not be rasterized — draw a placeholder. */
  chartFailed?: boolean;
  table?: PdfTable | null;
}

export interface PdfSection {
  /** Tab title; null for a single-tab (or legacy, tab-less) dashboard. */
  title: string | null;
  widgets: PdfWidget[];
}

export interface PdfFilterValue {
  label: string;
  value: string;
}

/**
 * Every string the document shows, supplied by the caller — this module is
 * imported by the studio (i18next) and by the public page (its own detached
 * instance), so it cannot own translations.
 */
export interface PdfLabels {
  /** "Gerado em {{when}}" — `when` already carries the timezone. */
  generatedAt: (when: string) => string;
  filters: string;
  noFilters: string;
  chartFailed: string;
  noData: string;
  page: (page: number, total: number) => string;
  moreRows: (count: number) => string;
}

export interface DashboardPdfInput {
  name: string;
  /** Pre-formatted, timezone-explicit timestamp (see PdfLabels.generatedAt). */
  generatedAt: string;
  filters: PdfFilterValue[];
  sections: PdfSection[];
  labels: PdfLabels;
}

const MARGIN = 40;
const FOOTER_SPACE = 26;

const INK = '#111827';
const MUTED = '#6b7280';
const RULE = '#e5e7eb';
const HEADER_FILL = '#f3f4f6';
const ZEBRA_FILL = '#fafafa';

const BODY_SIZE = 8.5;
const ROW_HEIGHT = 14;
const HEADER_HEIGHT = 16;
const CELL_PAD = 5;
const MIN_COL = 34;
const MAX_COL = 260;

/** Rows past this are summarized — a 50-page appendix helps nobody. */
export const MAX_TABLE_ROWS = 250;

/** Chart images never take more than this much vertical space. */
const MAX_IMAGE_HEIGHT = 250;

export function buildDashboardPdf(
  input: DashboardPdfInput,
  size: PdfPageSize = A4_LANDSCAPE,
): Uint8Array {
  const pdf = new PdfWriter(size);
  const left = MARGIN;
  const contentWidth = size.width - MARGIN * 2;
  const pageBottom = size.height - MARGIN - FOOTER_SPACE;
  const { labels } = input;

  let y = MARGIN;

  const newPage = () => {
    pdf.addPage();
    y = MARGIN;
  };

  /** Breaks to a new page unless `needed` points still fit below the cursor. */
  const ensure = (needed: number) => {
    if (y + needed > pageBottom && y > MARGIN) newPage();
  };

  const write = (text: string, fontSize: number, options: { bold?: boolean; color?: string } = {}) => {
    pdf.text(left, y + fontSize * 0.8, text, { size: fontSize, ...options });
    y += fontSize * 1.35;
  };

  newPage();

  // ---- header ---------------------------------------------------------
  write(input.name, 20, { bold: true, color: INK });
  y += 2;
  write(labels.generatedAt(input.generatedAt), 9, { color: MUTED });

  const filterText =
    input.filters.length === 0
      ? labels.noFilters
      : `${labels.filters}: ${input.filters
          .map((filter) => `${filter.label} = ${filter.value}`)
          .join('   ·   ')}`;
  for (const line of wrapText(filterText, 9, contentWidth, 3)) {
    write(line, 9, { color: MUTED });
  }

  y += 6;
  pdf.line(left, y, left + contentWidth, y, RULE);
  y += 16;

  // ---- sections -------------------------------------------------------
  input.sections.forEach((section, index) => {
    if (index > 0) newPage();

    if (section.title !== null && section.title !== '') {
      write(section.title, 13, { bold: true, color: INK });
      pdf.line(left, y, left + contentWidth, y, RULE);
      y += 12;
    }

    if (section.widgets.length === 0) {
      write(labels.noData, 9, { color: MUTED });
      return;
    }

    for (const widget of section.widgets) drawWidget(widget);
  });

  // ---- footers (page count is only known now) --------------------------
  const total = pdf.pageCount;
  for (let page = 0; page < total; page++) {
    pdf.selectPage(page);
    const baseline = size.height - MARGIN + 12;
    pdf.line(left, size.height - MARGIN + 2, left + contentWidth, size.height - MARGIN + 2, RULE);
    pdf.text(left, baseline, truncateToWidth(input.name, 8, contentWidth / 2), {
      size: 8,
      color: MUTED,
    });
    pdf.text(left, baseline, labels.page(page + 1, total), {
      size: 8,
      color: MUTED,
      align: 'right',
      width: contentWidth,
    });
  }

  return pdf.build();

  function drawWidget(widget: PdfWidget): void {
    const image = widget.image ?? null;
    const box = image === null ? null : fitImage(image, contentWidth);

    // The name and the first thing under it belong on the same page.
    ensure(16 + (box?.height ?? 30));
    write(widget.name, 11, { bold: true, color: INK });

    if (image !== null && box !== null) {
      pdf.image(image, left, y, box.width, box.height);
      y += box.height + 10;
      return;
    }

    if (widget.chartFailed === true) {
      drawPlaceholder(labels.chartFailed);
    }

    if (widget.table && widget.table.rows.length > 0) {
      drawTable(widget.table);
      y += 10;
      return;
    }

    if (widget.chartFailed !== true) {
      write(labels.noData, 9, { color: MUTED });
    }
    y += 6;
  }

  function drawPlaceholder(message: string): void {
    const height = 34;
    ensure(height);
    pdf.rect(left, y, contentWidth, height, HEADER_FILL);
    pdf.text(left, y + 21, message, {
      size: 9,
      color: MUTED,
      align: 'center',
      width: contentWidth,
    });
    y += height + 8;
  }

  function drawTable(table: PdfTable): void {
    const columnCount = Math.max(
      table.headers.length,
      ...table.rows.map((row) => row.length),
      1,
    );
    const headers = Array.from({ length: columnCount }, (_, i) => String(table.headers[i] ?? ''));
    const hasHeader = headers.some((header) => header !== '');
    const rows = table.rows.slice(0, MAX_TABLE_ROWS);
    const widths = columnWidths(headers, rows, columnCount, contentWidth);

    const drawHeader = () => {
      if (!hasHeader) return;
      pdf.rect(left, y, contentWidth, HEADER_HEIGHT, HEADER_FILL);
      let x = left;
      headers.forEach((header, index) => {
        const width = widths[index];
        pdf.text(x + CELL_PAD, y + 11, truncateToWidth(header, BODY_SIZE, width - CELL_PAD * 2, true), {
          size: BODY_SIZE,
          bold: true,
          color: INK,
        });
        x += width;
      });
      y += HEADER_HEIGHT;
    };

    ensure(HEADER_HEIGHT + ROW_HEIGHT * 2);
    drawHeader();

    rows.forEach((row, rowIndex) => {
      // A row is atomic: if it does not fit, the page breaks BEFORE it and the
      // header repeats on the next one.
      if (y + ROW_HEIGHT > pageBottom) {
        newPage();
        drawHeader();
      }

      if (rowIndex % 2 === 1) pdf.rect(left, y, contentWidth, ROW_HEIGHT, ZEBRA_FILL);

      let x = left;
      for (let column = 0; column < columnCount; column++) {
        const width = widths[column];
        const value = row[column];
        const numeric = typeof value === 'number';
        const text = truncateToWidth(cellText(value), BODY_SIZE, width - CELL_PAD * 2);
        pdf.text(x + CELL_PAD, y + 10, text, {
          size: BODY_SIZE,
          color: INK,
          align: numeric ? 'right' : 'left',
          width: numeric ? width - CELL_PAD * 2 : 0,
        });
        x += width;
      }

      y += ROW_HEIGHT;
      pdf.line(left, y, left + contentWidth, y, RULE, 0.4);
    });

    const hidden = table.rows.length - rows.length;
    if (hidden > 0) {
      y += 4;
      write(labels.moreRows(hidden), 8, { color: MUTED });
    }
  }
}

function cellText(value: PdfCell | undefined): string {
  if (value === undefined || value === null) return '';
  return typeof value === 'number' ? String(value) : value;
}

/**
 * Column widths from the content: each column asks for what its widest sampled
 * cell needs (clamped), then the row is scaled to exactly fill the page width —
 * a table that stops two thirds across looks like a bug.
 */
export function columnWidths(
  headers: string[],
  rows: PdfCell[][],
  columnCount: number,
  available: number,
): number[] {
  const sample = rows.slice(0, 60);
  const desired = Array.from({ length: columnCount }, (_, index) => {
    let width = textWidth(String(headers[index] ?? ''), BODY_SIZE, true);
    for (const row of sample) {
      const candidate = textWidth(cellText(row[index]), BODY_SIZE);
      if (candidate > width) width = candidate;
    }
    return Math.min(MAX_COL, Math.max(MIN_COL, width + CELL_PAD * 2));
  });

  const total = desired.reduce((sum, width) => sum + width, 0);
  if (total === 0) return desired.map(() => available / columnCount);

  const scale = available / total;
  const scaled = desired.map((width) => width * scale);

  // Rounding drift would leave a hairline gap at the right edge.
  const drift = available - scaled.reduce((sum, width) => sum + width, 0);
  scaled[scaled.length - 1] += drift;
  return scaled;
}

/** Scales an image into the content box, preserving its aspect ratio. */
export function fitImage(
  image: PdfImageData,
  maxWidth: number,
  maxHeight = MAX_IMAGE_HEIGHT,
): { width: number; height: number } {
  const ratio = image.height / Math.max(1, image.width);
  let width = Math.min(maxWidth, image.width);
  let height = width * ratio;

  if (height > maxHeight) {
    height = maxHeight;
    width = height / Math.max(0.0001, ratio);
  }

  return { width, height };
}
