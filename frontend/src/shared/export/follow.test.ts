import { expect, it, vi } from 'vitest';
import { FileFailed, type FileInTheMaking, followFile } from './follow';

const file = (change: Partial<FileInTheMaking>): FileInTheMaking => ({
  ulid: 'f',
  status: 'waiting',
  rows: 0,
  total: null,
  error: null,
  ...change,
});
const { signal } = new AbortController();

it('tells how far the file is until it is there', async () => {
  const look = vi
    .fn()
    .mockResolvedValueOnce(file({ status: 'running', rows: 1, total: 2 }))
    .mockResolvedValueOnce(file({ status: 'ready', rows: 2, total: 2 }));
  const told: number[] = [];
  const made = await followFile(file({}), look, ({ rows }) => told.push(rows), signal, 1);
  expect(made.status).toBe('ready');
  expect(told).toEqual([0, 1]);
});

it('fails with the code of the server, and with what the way there gives', async () => {
  const failed = file({ status: 'failed', error: 'export.too_large' });
  await expect(followFile(failed, vi.fn(), vi.fn(), signal, 1)).rejects.toEqual(
    new FileFailed('export.too_large'),
  );
  const broken = vi.fn().mockRejectedValue(new Error('offline'));
  await expect(followFile(file({}), broken, vi.fn(), signal, 1)).rejects.toThrow('offline');
});

it('stops asking when nobody waits', async () => {
  const stop = new AbortController();
  const look = vi.fn();
  const waiting = followFile(
    file({}),
    look,
    () => setTimeout(() => stop.abort()),
    stop.signal,
    60_000,
  );
  await expect(waiting).rejects.toMatchObject({ name: 'AbortError' });
  expect(look).not.toHaveBeenCalled();
});
