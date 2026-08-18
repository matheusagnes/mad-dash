// A minimal PDF writer, hand-rolled and dependency-free.
//
// Same reasoning as the .xlsx writer next door (shared/export/xlsx.ts): the
// file format is a container we only need a corner of, and every library that
// does this weighs more than the entire studio bundle. What we need is text,
// rules, filled rectangles and raster images — about 200 lines of PDF syntax,
// against ~100KB gzipped of jsPDF.
//
// The shape of a PDF, for whoever edits this next:
//
//   %PDF-1.4                    header
//   1 0 obj … endobj            body — numbered objects, any order
//   …
//   xref                        the CROSS-REFERENCE table: the byte offset of
//   0 65535 f                   every object, which is why this class tracks
//   0000000015 00000 n          offsets while it serializes instead of
//   …                           formatting a string and hoping
//   trailer << /Root 1 0 R … >>
//   startxref
//   <offset of "xref">
//   %%EOF
//
// Coordinates: PDF's origin is the BOTTOM-left and y grows upward. Every
// public method here takes TOP-left coordinates (like the DOM) and converts,
// because layout code that has to flip its own y is layout code with bugs.
//
// Content streams are left UNCOMPRESSED on purpose: they are a rounding error
// next to the chart images, and a searchable PDF whose text is also greppable
// in the raw bytes is much easier to test and to debug. Images ARE compressed
// (FlateDecode, via fflate — already a dependency of the xlsx writer).

import { zlibSync } from 'fflate';
import { pdfLiteral, textWidth } from './text';

/** Decoded raster: 8-bit RGB samples, row-major, no alpha. */
export interface PdfImageData {
  rgb: Uint8Array;
  width: number;
  height: number;
}

export interface PdfPageSize {
  width: number;
  height: number;
}

/** A4 landscape, in points — a dashboard is wider than it is tall. */
export const A4_LANDSCAPE: PdfPageSize = { width: 842, height: 595 };

export type PdfAlign = 'left' | 'right' | 'center';

export interface PdfTextOptions {
  size?: number;
  bold?: boolean;
  /** `#rrggbb`. */
  color?: string;
  align?: PdfAlign;
  /** Right/center alignment measures against this box width from `x`. */
  width?: number;
}

const FONT_REGULAR = '/F1';
const FONT_BOLD = '/F2';

function latin1(text: string): Uint8Array {
  const out = new Uint8Array(text.length);
  for (let i = 0; i < text.length; i++) out[i] = text.charCodeAt(i) & 0xff;
  return out;
}

function concat(chunks: Uint8Array[]): Uint8Array {
  let length = 0;
  for (const chunk of chunks) length += chunk.length;
  const out = new Uint8Array(length);
  let offset = 0;
  for (const chunk of chunks) {
    out.set(chunk, offset);
    offset += chunk.length;
  }
  return out;
}

/** `#rrggbb` → the `r g b` operands PDF wants (0-1, three decimals). */
function color(hex: string): string {
  const value = hex.replace('#', '');
  const full = value.length === 3 ? value.replace(/./g, (c) => c + c) : value;
  const channel = (index: number) => {
    const byte = Number.parseInt(full.slice(index * 2, index * 2 + 2), 16);
    return ((Number.isFinite(byte) ? byte : 0) / 255).toFixed(3);
  };
  return `${channel(0)} ${channel(1)} ${channel(2)}`;
}

function round(value: number): string {
  return (Math.round(value * 100) / 100).toString();
}

export class PdfWriter {
  readonly size: PdfPageSize;

  /** Object bodies, index + 1 = object number. `null` = allocated, not filled. */
  private objects: (Uint8Array | null)[] = [];

  /** One content-operator list per page. */
  private pages: string[][] = [];

  /** Image XObjects used by each page: resource name → object number. */
  private pageImages: Map<string, number>[] = [];

  private current = -1;

  private readonly catalogRef: number;

  private readonly pagesRef: number;

  private readonly fontRegularRef: number;

  private readonly fontBoldRef: number;

  constructor(size: PdfPageSize = A4_LANDSCAPE) {
    this.size = size;
    this.catalogRef = this.alloc();
    this.pagesRef = this.alloc();
    this.fontRegularRef = this.alloc();
    this.fontBoldRef = this.alloc();
  }

  get pageCount(): number {
    return this.pages.length;
  }

  /** Starts a new page and makes it current. Returns its index. */
  addPage(): number {
    this.pages.push([]);
    this.pageImages.push(new Map());
    this.current = this.pages.length - 1;
    return this.current;
  }

  /** Draws on an already-created page (footers, page numbers). */
  selectPage(index: number): void {
    if (index < 0 || index >= this.pages.length) throw new Error(`no page ${index}`);
    this.current = index;
  }

  /** Baseline text at (x, y) measured from the TOP-left of the page. */
  text(x: number, y: number, value: string, options: PdfTextOptions = {}): void {
    const { size = 10, bold = false, color: hex = '#111827', align = 'left', width = 0 } = options;
    const content = value ?? '';
    if (content === '') return;

    let left = x;
    if (align !== 'left' && width > 0) {
      const drawn = textWidth(content, size, bold);
      left = align === 'right' ? x + width - drawn : x + (width - drawn) / 2;
    }

    this.op(
      `BT ${color(hex)} rg ${bold ? FONT_BOLD : FONT_REGULAR} ${round(size)} Tf ` +
        `${round(left)} ${round(this.size.height - y)} Td (${pdfLiteral(content)}) Tj ET`,
    );
  }

  /** Filled rectangle, top-left anchored. */
  rect(x: number, y: number, width: number, height: number, fill: string): void {
    this.op(
      `${color(fill)} rg ${round(x)} ${round(this.size.height - y - height)} ` +
        `${round(width)} ${round(height)} re f`,
    );
  }

  /** Hairline rule, top-left anchored coordinates. */
  line(x1: number, y1: number, x2: number, y2: number, stroke = '#e5e7eb', width = 0.5): void {
    this.op(
      `${color(stroke)} RG ${round(width)} w ${round(x1)} ${round(this.size.height - y1)} m ` +
        `${round(x2)} ${round(this.size.height - y2)} l S`,
    );
  }

  /**
   * Registers a raster and draws it at (x, y) with the given box, top-left
   * anchored. The samples are Flate-compressed once, here; drawing the same
   * decoded image twice would add a second copy, which no caller does.
   */
  image(data: PdfImageData, x: number, y: number, width: number, height: number): void {
    const ref = this.alloc();
    const compressed = zlibSync(data.rgb, { level: 6 });
    this.fill(
      ref,
      this.stream(
        `/Type /XObject /Subtype /Image /Width ${data.width} /Height ${data.height} ` +
          '/ColorSpace /DeviceRGB /BitsPerComponent 8 /Filter /FlateDecode',
        compressed,
      ),
    );

    const page = this.pageImages[this.current];
    const name = `Im${page.size}`;
    page.set(name, ref);

    this.op(
      `q ${round(width)} 0 0 ${round(height)} ${round(x)} ` +
        `${round(this.size.height - y - height)} cm /${name} Do Q`,
    );
  }

  /** Serializes the document. */
  build(): Uint8Array {
    if (this.pages.length === 0) this.addPage();

    const pageRefs: number[] = [];

    this.pages.forEach((ops, index) => {
      const contentRef = this.alloc();
      const pageRef = this.alloc();
      pageRefs.push(pageRef);

      this.fill(contentRef, this.stream('', latin1(ops.join('\n'))));

      const images = [...this.pageImages[index]]
        .map(([name, ref]) => `/${name} ${ref} 0 R`)
        .join(' ');

      this.fill(
        pageRef,
        latin1(
          `<< /Type /Page /Parent ${this.pagesRef} 0 R ` +
            `/MediaBox [0 0 ${round(this.size.width)} ${round(this.size.height)}] ` +
            `/Resources << /Font << /F1 ${this.fontRegularRef} 0 R /F2 ${this.fontBoldRef} 0 R >>` +
            (images === '' ? '' : ` /XObject << ${images} >>`) +
            ` >> /Contents ${contentRef} 0 R >>`,
        ),
      );
    });

    this.fill(this.catalogRef, latin1(`<< /Type /Catalog /Pages ${this.pagesRef} 0 R >>`));
    this.fill(
      this.pagesRef,
      latin1(
        `<< /Type /Pages /Count ${pageRefs.length} ` +
          `/Kids [${pageRefs.map((ref) => `${ref} 0 R`).join(' ')}] >>`,
      ),
    );
    this.fill(this.fontRegularRef, latin1(this.font('Helvetica')));
    this.fill(this.fontBoldRef, latin1(this.font('Helvetica-Bold')));

    // The binary comment on line 2 is what tells a transfer agent this is not
    // a text file; without it some tools "helpfully" rewrite line endings.
    const chunks: Uint8Array[] = [latin1('%PDF-1.4\n%\xE2\xE3\xCF\xD3\n')];
    let offset = chunks[0].length;
    const offsets: number[] = [];

    this.objects.forEach((body, index) => {
      const number = index + 1;
      const object = concat([
        latin1(`${number} 0 obj\n`),
        body ?? latin1('<< >>'),
        latin1('\nendobj\n'),
      ]);
      offsets.push(offset);
      chunks.push(object);
      offset += object.length;
    });

    const xrefOffset = offset;
    const xref = [`xref\n0 ${this.objects.length + 1}\n`, '0000000000 65535 f \n'];
    for (const entry of offsets) xref.push(`${String(entry).padStart(10, '0')} 00000 n \n`);

    chunks.push(latin1(xref.join('')));
    chunks.push(
      latin1(
        `trailer\n<< /Size ${this.objects.length + 1} /Root ${this.catalogRef} 0 R >>\n` +
          `startxref\n${xrefOffset}\n%%EOF\n`,
      ),
    );

    return concat(chunks);
  }

  private font(name: string): string {
    return `<< /Type /Font /Subtype /Type1 /BaseFont /${name} /Encoding /WinAnsiEncoding >>`;
  }

  private stream(dict: string, data: Uint8Array): Uint8Array {
    const head = `<< ${dict === '' ? '' : `${dict} `}/Length ${data.length} >>\nstream\n`;
    return concat([latin1(head), data, latin1('\nendstream')]);
  }

  private op(operator: string): void {
    if (this.current < 0) this.addPage();
    this.pages[this.current].push(operator);
  }

  private alloc(): number {
    this.objects.push(null);
    return this.objects.length;
  }

  private fill(number: number, body: Uint8Array): void {
    this.objects[number - 1] = body;
  }
}
