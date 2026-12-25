// The agent answers with real GFM — tables above all. This suite is the
// regression guard for the pipeline swap (hand-rolled parser →
// react-markdown + remark-gfm): tables must render as tables, and raw HTML
// must STILL never reach the DOM.
import { render, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { AssistantMarkdown, preloadMarkdown, renderMarkdown } from '../lib/markdown';

/**
 * The pipeline is code-split, so a first render lands on the Suspense
 * fallback (the raw text). Every case here waits for the real renderer to
 * mount — `findBy` resolves instantly once the chunk is in the module cache,
 * so only the first call in this file actually awaits a load.
 */
async function show(source: string) {
  const result = render(<div data-testid="md">{renderMarkdown(source)}</div>);
  await screen.findByTestId('assistant-markdown');
  return result;
}

describe('AssistantMarkdown — code splitting', () => {
  // MUST stay the FIRST describe in this file: once any other case has
  // awaited the renderer, the chunk is in the module cache and the fallback
  // never appears again.
  it('shows the raw text while the renderer chunk is still loading', async () => {
    const { container } = render(<div data-testid="md">{renderMarkdown('**negrito**')}</div>);

    // Suspense fallback: legible prose, not a spinner and not a blank box.
    expect(screen.getByTestId('assistant-markdown-fallback')).toBeInTheDocument();
    expect(container.textContent).toContain('**negrito**');
    expect(container.querySelector('strong')).toBeNull();

    // ...and it upgrades in place once the chunk lands.
    await screen.findByTestId('assistant-markdown');
    expect(screen.getByText('negrito').tagName).toBe('STRONG');
    expect(screen.queryByTestId('assistant-markdown-fallback')).not.toBeInTheDocument();
  });

  it('exposes an idempotent preload for the dock to call on open', () => {
    expect(() => {
      preloadMarkdown();
      preloadMarkdown();
    }).not.toThrow();
  });
});

describe('AssistantMarkdown — other sites', () => {
  it('never loads an image, which would take data out without a click', async () => {
    const { container } = await show('Total ![the chart](https://elsewhere.example/?d=secret) done');

    expect(container.querySelector('img')).toBeNull();
    expect(container.innerHTML).not.toContain('elsewhere.example');
    expect(container.textContent).toContain('Total the chart done');
  });
});

describe('AssistantMarkdown — inline', () => {
  it('renders bold, italic and inline code', async () => {
    await show('Um **negrito**, um *itálico* e um `código`.');
    expect(screen.getByText('negrito').tagName).toBe('STRONG');
    expect(screen.getByText('itálico').tagName).toBe('EM');
    expect(screen.getByText('código').tagName).toBe('CODE');
  });

  it('renders GFM strikethrough', async () => {
    await show('~~riscado~~');
    expect(screen.getByText('riscado').tagName).toBe('DEL');
  });

  it('opens links in a new tab without leaking the opener', async () => {
    await show('[docs](https://example.test/docs)');
    const link = screen.getByRole('link', { name: 'docs' });
    expect(link).toHaveAttribute('href', 'https://example.test/docs');
    expect(link).toHaveAttribute('target', '_blank');
    expect(link.getAttribute('rel')).toContain('noopener');
  });
});

describe('AssistantMarkdown — blocks', () => {
  it('renders bullet lists', async () => {
    const { container } = await show('Itens:\n\n- um\n- dois');
    expect(container.querySelectorAll('ul li')).toHaveLength(2);
    expect(screen.getByText('um')).toBeInTheDocument();
  });

  it('renders ordered lists separately from bullets', async () => {
    const { container } = await show('1. um\n2. dois\n\n- outro');
    expect(container.querySelectorAll('ol li')).toHaveLength(2);
    expect(container.querySelectorAll('ul li')).toHaveLength(1);
  });

  it('renders fenced code blocks and keeps the language on the code element', async () => {
    const { container } = await show('Veja:\n\n```sql\nSELECT 1\n```\n\npronto');
    const code = container.querySelector('pre code');
    expect(code?.textContent?.trim()).toBe('SELECT 1');
    expect(code?.className).toContain('language-sql');
    // The fenced block must not end up inside a second <pre>.
    expect(container.querySelectorAll('pre')).toHaveLength(1);
    expect(screen.getByText('pronto')).toBeInTheDocument();
  });

  it('renders real headings, scaled down for the dock', async () => {
    await show('# Um\n\n## Resumo\n\ntexto');
    expect(screen.getByText('Um').tagName).toBe('H1');
    expect(screen.getByText('Resumo').tagName).toBe('H2');
  });

  it('renders blockquotes and horizontal rules', async () => {
    const { container } = await show('> citação\n\n---\n');
    expect(container.querySelector('blockquote')).not.toBeNull();
    expect(container.querySelector('hr')).not.toBeNull();
  });

  it('keeps paragraphs separated by blank lines', async () => {
    const { container } = await show('um\n\ndois');
    expect(container.querySelectorAll('p')).toHaveLength(2);
  });

  it('returns nothing for empty input', async () => {
    const { container } = await show('');
    expect(container.querySelector('[data-testid="md"]')?.textContent).toBe('');
  });
});

describe('AssistantMarkdown — GFM tables', () => {
  const TABLE = [
    '| Nome | Engine | Status |',
    '| --- | --- | --- |',
    '| Demo Sales | sqlite | ok |',
    '| Prod | pgsql | erro |',
  ].join('\n');

  it('renders a pipe table as a real table (the raw-pipes regression)', async () => {
    const { container } = await show(TABLE);

    expect(container.querySelector('table')).not.toBeNull();
    expect(container.querySelectorAll('thead th')).toHaveLength(3);
    expect(container.querySelectorAll('tbody tr')).toHaveLength(2);
    expect(screen.getByText('Demo Sales')).toBeInTheDocument();
    // No stray pipe characters left over from the source.
    expect(container.textContent).not.toContain('|');
  });

  it('wraps the table in its own horizontal scroller', async () => {
    const { container } = await show(TABLE);
    const wrapper = container.querySelector('table')?.parentElement;
    expect(wrapper?.className).toContain('overflow-x-auto');
  });

  it('renders task lists with read-only checkboxes', async () => {
    const { container } = await show('- [x] feito\n- [ ] pendente');
    const boxes = container.querySelectorAll('input[type="checkbox"]');
    expect(boxes).toHaveLength(2);
    expect((boxes[0] as HTMLInputElement).checked).toBe(true);
    expect((boxes[0] as HTMLInputElement).readOnly).toBe(true);
    expect((boxes[1] as HTMLInputElement).checked).toBe(false);
  });
});

describe('AssistantMarkdown — safety', () => {
  it('never injects raw HTML from the model', async () => {
    const { container } = await show('<script>alert(1)</script> <b>bold?</b>');
    expect(container.querySelector('script')).toBeNull();
    expect(container.querySelector('b')).toBeNull();
    expect(container.textContent).toContain('<script>alert(1)</script>');
  });

  it('drops an html img with an onerror payload', async () => {
    const { container } = await show('<img src=x onerror="alert(1)">');
    expect(container.querySelector('img')).toBeNull();
  });
});

describe('AssistantMarkdown — memoization', () => {
  it('reuses the same element type so React can bail out on equal text', async () => {
    const a = renderMarkdown('igual');
    const b = renderMarkdown('igual');
    expect((a as { type: unknown }).type).toBe(AssistantMarkdown);
    expect((a as { props: unknown }).props).toEqual((b as { props: unknown }).props);
  });
});
