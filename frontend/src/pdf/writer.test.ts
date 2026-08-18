import { describe, expect, it } from 'vitest';
import { A4_LANDSCAPE, PdfWriter } from './writer';

/** PDF bytes as a latin1 string — byte 0xF3 reads back as 'ó', which is what
 *  makes "is the accented text really in there?" a one-line assertion. */
function asLatin1(bytes: Uint8Array): string {
  let out = '';
  for (const byte of bytes) out += String.fromCharCode(byte);
  return out;
}

describe('pdf/writer — document structure', () => {
  it('writes a well-formed file: header, objects, xref, trailer, EOF', () => {
    const pdf = new PdfWriter();
    pdf.addPage();
    pdf.text(40, 40, 'Hello');

    const text = asLatin1(pdf.build());

    expect(text.startsWith('%PDF-1.4\n')).toBe(true);
    expect(text).toContain('/Type /Catalog');
    expect(text).toContain('/Type /Pages');
    expect(text).toContain('/Type /Page ');
    expect(text).toContain('trailer');
    expect(text.trimEnd().endsWith('%%EOF')).toBe(true);
  });

  it('points every xref offset at the object it claims', () => {
    const pdf = new PdfWriter();
    pdf.addPage();
    pdf.text(40, 40, 'one');
    pdf.addPage();
    pdf.text(40, 40, 'two');

    const text = asLatin1(pdf.build());

    const startxref = Number(/startxref\n(\d+)/.exec(text)?.[1]);
    expect(Number.isFinite(startxref)).toBe(true);
    expect(text.slice(startxref, startxref + 4)).toBe('xref');

    const offsets = [...text.matchAll(/^(\d{10}) 00000 n $/gm)].map((match) => Number(match[1]));
    expect(offsets.length).toBeGreaterThan(4);
    offsets.forEach((offset, index) => {
      expect(text.slice(offset, offset + 32)).toMatch(new RegExp(`^${index + 1} 0 obj`));
    });

    // /Size counts the free object 0 as well.
    const size = Number(/\/Size (\d+)/.exec(text)?.[1]);
    expect(size).toBe(offsets.length + 1);
  });

  it('declares both base-14 fonts with WinAnsiEncoding', () => {
    const text = asLatin1(new PdfWriter().build());

    expect(text).toContain('/BaseFont /Helvetica /Encoding /WinAnsiEncoding');
    expect(text).toContain('/BaseFont /Helvetica-Bold /Encoding /WinAnsiEncoding');
  });

  it('keeps one /Type /Page per page and lists them all as Kids', () => {
    const pdf = new PdfWriter();
    pdf.addPage();
    pdf.addPage();
    pdf.addPage();

    const text = asLatin1(pdf.build());

    expect(text.match(/\/Type \/Page /g)).toHaveLength(3);
    expect(text).toContain('/Count 3');
    expect(pdf.pageCount).toBe(3);
  });

  it('draws text as text — searchable, escaped, and in the right font', () => {
    const pdf = new PdfWriter();
    pdf.addPage();
    pdf.text(10, 20, 'Relatório (2026) \\ final', { bold: true, size: 12 });

    const text = asLatin1(pdf.build());

    expect(text).toContain('(Relatório \\(2026\\) \\\\ final) Tj');
    expect(text).toContain('/F2 12 Tf');
  });

  it('flips y so callers can think top-left', () => {
    const pdf = new PdfWriter({ width: 200, height: 100 });
    pdf.addPage();
    pdf.text(10, 30, 'x');
    pdf.rect(0, 10, 50, 20, '#ffffff');

    const text = asLatin1(pdf.build());

    expect(text).toContain('10 70 Td'); // 100 - 30
    expect(text).toContain('0 70 50 20 re f'); // 100 - 10 - 20
  });

  it('embeds an image as a Flate-compressed RGB XObject referenced by the page', () => {
    const pdf = new PdfWriter();
    pdf.addPage();
    pdf.image({ rgb: new Uint8Array(2 * 2 * 3).fill(200), width: 2, height: 2 }, 0, 0, 100, 50);

    const text = asLatin1(pdf.build());

    expect(text).toContain('/Subtype /Image');
    expect(text).toContain('/ColorSpace /DeviceRGB');
    expect(text).toContain('/Filter /FlateDecode');
    expect(text).toContain('/XObject << /Im0');
    expect(text).toContain('/Im0 Do');
  });

  it('can go back to an earlier page to stamp a footer', () => {
    const pdf = new PdfWriter(A4_LANDSCAPE);
    pdf.addPage();
    pdf.addPage();
    pdf.selectPage(0);
    pdf.text(40, 500, 'footer of page one');

    expect(asLatin1(pdf.build())).toContain('(footer of page one) Tj');
    expect(() => pdf.selectPage(9)).toThrow();
  });
});
