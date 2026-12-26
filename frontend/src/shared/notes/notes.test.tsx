import { render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { ListCard } from '../blocks/ListCard';
import { rankingLines } from '../blocks/ranking';
import type { ListBlock } from '../blocks/types';
import { Markdown } from './Markdown';
import { readMarkdown } from './read';

const EVIL = '<img src=x onerror=alert(1)>';
const ULID = '01k0000000000000000000000a';

describe('the Markdown of a dashboard', () => {
  it('reads tables, with what each column says of its side', () => {
    const [table, after] = readMarkdown('| A | B |\n|---|--:|\n| **x** | 1 \\| 2 |\n| y |\ntext');
    expect(table).toEqual({
      kind: 'table',
      align: ['left', 'right'],
      head: [[{ text: 'A' }], [{ text: 'B' }]],
      rows: [
        [[{ text: 'x', bold: true }], [{ text: '1 | 2' }]],
        [[{ text: 'y' }], []],
      ],
    });
    expect(after).toEqual({ kind: 'text', runs: [{ text: 'text' }] });
  });

  it('does not take a line with a bar for a table', () => {
    expect(readMarkdown('a | b\nc').map(({ kind }) => kind)).toEqual(['text', 'text']);
  });

  it('leaves code as it is, also when nobody closes it', () => {
    expect(readMarkdown('```sql\n# not a heading\n\n**x**\n```\nafter')).toEqual([
      { kind: 'code', text: '# not a heading\n\n**x**' },
      { kind: 'text', runs: [{ text: 'after' }] },
    ]);
    expect(readMarkdown('```\nopen')).toEqual([{ kind: 'code', text: 'open' }]);
  });

  it('shows the pictures of the dashboard, and none of another place', async () => {
    URL.createObjectURL = vi.fn(() => 'blob:here');
    URL.revokeObjectURL = vi.fn();
    const load = vi.fn(async () => new Blob());
    const { container } = render(
      <Markdown text={`![Map](picture:${ULID})\n![x](https://evil.example/a.png)`} load={load} />,
    );
    expect(await screen.findByRole('img', { name: 'Map' })).toHaveAttribute('src', 'blob:here');
    expect(load).toHaveBeenCalledWith(ULID);
    expect(container.querySelectorAll('img')).toHaveLength(1);
  });

  it('is never HTML', () => {
    const text = `| ${EVIL} |\n|---|\n| ${EVIL} |\n\n\`\`\`\n${EVIL}\n\`\`\``;
    const { container } = render(<Markdown text={text} />);
    expect(container.querySelector('img')).toBeNull();
    expect(screen.getAllByText(EVIL)).toHaveLength(3);
  });
});

describe('a list by a template', () => {
  const block: ListBlock = {
    type: 'list',
    template: '**{{#}}.** {{ Ticket médio }} of {{who}} {{gone}}',
    fields: [{ key: 'Ticket médio', format: { kind: 'percent' } }, { key: 'who' }],
    items: [
      { title: 'a', values: [0.5, `**${EVIL}**`] },
      { title: 'b', values: [null, 'Bia'] },
    ],
  };

  it('writes the values of each row, which are neither styles nor HTML', () => {
    const { container } = render(<ListCard block={block} />);
    const [first, second] = screen.getAllByRole('listitem');
    expect(first).toHaveTextContent(`1. 50% of **${EVIL}** {{gone}}`);
    expect(second).toHaveTextContent('2. – of Bia');
    expect(container.querySelector('img')).toBeNull();
    expect(first!.querySelectorAll('strong')).toHaveLength(1);
  });

  it('gives the same to the paper', () => {
    expect(rankingLines(block)[1]).toEqual([
      { kind: 'text', runs: [{ text: '2.', bold: true }, { text: ' – of Bia {{gone}}' }] },
    ]);
  });
});
