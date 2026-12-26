import { act, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import '@/app/i18n';
import type { TableBlock } from '../blocks/types';
import { BlockRenderer } from '../blocks/BlockRenderer';
import { namedCards } from './data';
import { OwnCard } from './OwnCard';

const hostile = '<img src=x onerror=alert(1)>';
const table = {
  type: 'table',
  columns: [{ key: 'name', label: 'Name' }],
  rows: [{ name: hostile }],
} as unknown as TableBlock;

/** The other end of the frame that is on the page, as frame.html would have it. */
function inside() {
  const frame = document.querySelector('iframe')!;
  const post = vi.spyOn(frame.contentWindow!, 'postMessage').mockImplementation(() => {});
  fireEvent.load(frame);
  const [first, , ports] = post.mock.calls[0] as unknown as [Told, string, MessagePort[]];
  const got: Array<{ state?: Told['state']; ping?: boolean }> = [];
  ports[0].onmessage = ({ data }) => got.push(data);
  return { first, got, port: ports[0], post, frame };
}
interface Told {
  code: string;
  state: { rows?: unknown[][]; cards?: Record<string, { rows: unknown[][] }>; filters?: object };
}

/** Lets the messages of a port arrive, which fake timers do not hold. */
const arrive = () => act(() => new Promise<void>((done) => setImmediate(() => setImmediate(done))));

beforeEach(() => vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval', 'Date'] }));
afterEach(() => vi.useRealTimers());

it('gives the rows of a table to its code, in a frame that is nobody', () => {
  render(<BlockRenderer block={{ ...table, html: '<b>mine</b>' }} />);
  const { first, frame, post } = inside();
  expect(frame.getAttribute('sandbox')).toBe('allow-scripts');
  expect(frame.getAttribute('src')).toBe('/frame.html');
  expect(document.querySelector('img')).toBeNull();
  expect(first.code).toBe('<b>mine</b>');
  expect(first.state.rows).toEqual([[hostile]]);
  // A page that the code opened in its place gets nothing.
  fireEvent.load(frame);
  expect(post).toHaveBeenCalledTimes(1);
});

it('says that the browser is too old when the frame cannot be closed in it', async () => {
  render(
    <OwnCard item={{ html: '<b>', title: 'Mine' }} cards={{}} filters={{}} onFilter={vi.fn()} />,
  );
  inside().port.postMessage({ old: true });
  await arrive();
  expect(screen.getByText(/browser is too old/)).toBeInTheDocument();
  expect(document.querySelector('iframe')).toBeNull();
});

it('draws the table while the server sends no code', () => {
  render(<BlockRenderer block={table} />);
  expect(document.querySelector('iframe')).toBeNull();
  expect(screen.getByRole('table')).toBeInTheDocument();
});

it('changes a filter only when it is another value, and not over and over', async () => {
  const onFilter = vi.fn();
  render(
    <OwnCard
      item={{ html: '<b>', title: 'Mine' }}
      cards={namedCards({ sales: 'w1', gone: 'w2' }, (ulid) => (ulid === 'w1' ? table : undefined))}
      filters={{ region: 'south' }}
      onFilter={onFilter}
    />,
  );
  const { first, port } = inside();
  expect(first.state).toMatchObject({
    cards: { sales: { rows: [[hostile]] }, gone: null },
    filters: { region: 'south' },
  });
  port.postMessage({ filter: 'region', value: 'south' });
  port.postMessage({ filter: 'region', value: ['north', 'east'] });
  await arrive();
  expect(onFilter.mock.calls).toEqual([['region', 'north,east']]);
  for (let i = 0; i < 20; i++) port.postMessage({ filter: 'region', value: i });
  await arrive();
  expect(screen.getByRole('alert')).toHaveTextContent(/parou de responder|stopped answering/);
  expect(onFilter.mock.calls.length).toBeLessThan(16);
});

it('takes out a code that does not answer, until somebody tries again', async () => {
  render(<OwnCard item={{ html: '<b>' }} cards={{}} filters={{}} onFilter={vi.fn()} />);
  const { got, port } = inside();
  await act(async () => vi.advanceTimersByTime(6_000));
  await arrive();
  expect(got.filter(({ ping }) => ping)).toHaveLength(3);
  port.postMessage({ pong: true });
  await arrive();
  await act(async () => vi.advanceTimersByTime(8_000));
  expect(document.querySelector('iframe')).not.toBeNull();
  await act(async () => vi.advanceTimersByTime(2_000));
  expect(document.querySelector('iframe')).toBeNull();
  fireEvent.click(screen.getByRole('button'));
  expect(document.querySelector('iframe')).not.toBeNull();
});

it('says that a code which nobody let run is not there yet', () => {
  render(<OwnCard item={{ closed: true }} cards={{}} filters={{}} onFilter={vi.fn()} />);
  expect(document.querySelector('iframe')).toBeNull();
  expect(screen.getByText(/ainda não está disponível|not available yet/)).toBeInTheDocument();
});
