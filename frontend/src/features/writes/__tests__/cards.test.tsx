import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { ActionCard } from '@/shared/writes/ActionCard';
import { RecordsCard } from '@/shared/writes/RecordsCard';
import {
  askedOf,
  type WriteField,
  type Writer,
  type WriteTarget,
  type Written,
} from '@/shared/writes/types';
import { changeOf, fromInput, say, toInput, whereOf } from '@/shared/writes/values';

const fields: WriteField[] = [
  { name: 'id', label: 'Code', kind: 'integer', change: 'never', key: true },
  { name: 'region', label: 'Region', kind: 'text', change: 'always', required: true },
  { name: 'amount', label: 'Amount', kind: 'number', change: 'always', nullable: true },
];
const target: WriteTarget = {
  ulid: 't1',
  kind: 'table',
  name: 'Orders',
  description: null,
  fields,
  create: true,
  update: true,
  delete: true,
  mostRows: 5,
};
const hostile = '<img src=x onerror=alert(1)>';
const rows = [
  { key: [1], version: 'v1', values: [1, 'south', '10.50'] },
  { key: [2], version: 'v2', values: [2, hostile, null] },
];
const written: Written = {
  ulid: 'c1',
  kind: 'rows',
  status: 'done',
  by: 'Ana',
  at: '2027-01-01T10:00:00Z',
  entries: [{ do: 'update', key: [1], before: { region: 'south' }, after: { region: 'north' } }],
  undoable: true,
  undone: false,
};

function writerOf(more: Partial<Writer> = {}) {
  return {
    target: vi.fn().mockResolvedValue(target),
    records: vi.fn().mockResolvedValue({ rows, page: 1, more: false }),
    change: vi.fn().mockResolvedValue(written),
    call: vi.fn().mockResolvedValue({ ...written, kind: 'call', undoable: false }),
    past: vi.fn().mockResolvedValue([written]),
    undo: vi.fn().mockResolvedValue({ ...written, kind: 'undo', undoable: false }),
    wrote: vi.fn(),
    ...more,
  };
}

const press = (name: string | RegExp) =>
  act(async () => {
    fireEvent.click(screen.getByRole('button', { name }));
  });

beforeEach(async () => {
  await i18n.changeLanguage('en');
  // jsdom has no dialogs.
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true;
  };
  HTMLDialogElement.prototype.close = function () {
    this.open = false;
  };
});

it('says a day in the order of the person, and the hour as the database has it', () => {
  const pt = { language: 'pt-BR', t: (key: string) => key } as never;
  expect(say('2026-01-02', pt, 'date')).toBe('02/01/2026');
  expect(say('2026-01-02 23:30:00', pt, 'datetime')).toBe('02/01/2026 23:30:00');
  expect(say('2026-13-45', pt, 'date')).toBe('2026-13-45');
  expect(say('2026-01-02', pt, 'text')).toBe('2026-01-02');
  expect(say('99.5', pt, 'number')).toBe('99,5');
  expect(say('9007199254740993.10', pt, 'number')).toBe('9.007.199.254.740.993,1');
});

it('shows what changes before it saves, and sends only that', async () => {
  const writer = writerOf();
  const { container } = render(<RecordsCard title="Orders" ulid="t1" writer={writer} />);
  await screen.findByText('south');
  expect(container.querySelector('img')).toBeNull();

  await press('Edit row 1');
  fireEvent.change(screen.getByLabelText('Region, Row 1'), { target: { value: 'north' } });
  await press('Delete row 2');
  expect(writer.change).not.toHaveBeenCalled();
  expect(screen.getByText('2 changes not saved yet')).toBeInTheDocument();

  await press('Review');
  const sheet = screen.getByRole('dialog');
  expect(within(sheet).getByText('south')).toBeInTheDocument();
  expect(within(sheet).getByText('north')).toBeInTheDocument();
  expect(within(sheet).queryByText('Amount', { selector: 'li:first-child th' })).toBeNull();
  await press('Save');
  expect(writer.change).toHaveBeenCalledWith('t1', expect.stringMatching(/^[0-9a-f]{32}$/), [
    { do: 'update', key: [1], version: 'v1', values: { region: 'north' } },
    { do: 'delete', key: [2], version: 'v2' },
  ]);
  await screen.findByText('Saved.');
  expect(writer.wrote).toHaveBeenCalled();
  expect(writer.records).toHaveBeenCalledTimes(2);
});

it('says that somebody else was first, and loads the rows again', async () => {
  const writer = writerOf({
    change: vi
      .fn()
      .mockRejectedValue({ code: 'write.conflict', details: { reason: 'changed', change: 0 } }),
  });
  render(<RecordsCard ulid="t1" writer={writer} />);
  await screen.findByText('south');
  await press('Delete row 1');
  await press('Review');
  await press('Save');
  expect(await screen.findByRole('alert')).toHaveTextContent('Someone else changed');
  await press('Load the rows again');
  await waitFor(() => expect(writer.records).toHaveBeenCalledTimes(2));
  expect(screen.queryByRole('dialog')).toBeNull();
});

it('sends the same request again when the answer was lost', async () => {
  const change = vi
    .fn()
    .mockRejectedValueOnce({ code: 'http.network', details: {} })
    .mockResolvedValue(written);
  render(<RecordsCard ulid="t1" writer={writerOf({ change })} />);
  await screen.findByText('south');
  await press('Delete row 1');
  await press('Review');
  await press('Save');
  await press('Save');
  expect(change.mock.calls[0]![1]).toBe(change.mock.calls[1]![1]);
});

it('asks before the button writes, and undoes', async () => {
  const writer = writerOf();
  render(<ActionCard title="New order" ulid="t1" writer={writer} where={{ region: ['west'] }} />);
  await press('New order');
  expect(screen.getByLabelText(/^Region/)).toHaveValue('west');
  fireEvent.change(screen.getByLabelText('Amount'), { target: { value: '1,5' } });
  await press('Review');
  expect(writer.change).not.toHaveBeenCalled();
  await press('Save');
  expect(writer.change).toHaveBeenCalledWith('t1', expect.any(String), [
    { do: 'create', values: { region: 'west', amount: '1.5' } },
  ]);
  await press('Undo');
  expect(writer.undo).toHaveBeenCalledWith('t1', 'c1');
  expect(screen.getByText(/The rows are as they were/)).toBeInTheDocument();
});

it('does not ask to confirm a row with nothing in it', async () => {
  const free = { ...target, fields: fields.map((field) => ({ ...field, required: false })) };
  const writer = writerOf({ target: vi.fn().mockResolvedValue(free) });
  render(<ActionCard title="New order" ulid="t1" writer={writer} />);
  await press('New order');
  await press('Review');
  expect(screen.getByRole('alert')).toHaveTextContent('Fill in at least one field.');
  fireEvent.change(screen.getByLabelText('Region'), { target: { value: 'north' } });
  await press('Review');
  await press('Save');
  expect(writer.change).toHaveBeenCalledWith('t1', expect.any(String), [
    { do: 'create', values: { region: 'north' } },
  ]);
});

it('tells what is wrong beside the field', async () => {
  const change = vi.fn().mockRejectedValue({
    code: 'validation.failed',
    details: { change: 0, fields: { amount: 'max' } },
  });
  render(
    <ActionCard
      title="New order"
      ulid="t1"
      writer={writerOf({ change })}
      where={{ region: ['west'] }}
    />,
  );
  await press('New order');
  await press('Review');
  await press('Save');
  expect(await screen.findByText('larger than allowed')).toBeInTheDocument();
  expect(screen.getByLabelText('Amount')).toHaveAttribute('aria-invalid', 'true');
});

it('says why nothing is written', async () => {
  const { rerender } = render(<ActionCard title="New" ulid="t1" writer={writerOf()} closed />);
  expect(screen.queryByRole('button')).toBeNull();
  const off = writerOf({ target: vi.fn().mockResolvedValue({ ...target, unwritable: 'login' }) });
  rerender(<RecordsCard key="b" ulid="t1" writer={off} />);
  expect(await screen.findByText(/no login to write with/)).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'New row' })).toBeNull();
});

it('reads and writes values as they are', () => {
  const moment: WriteField = {
    name: 'at',
    label: 'At',
    kind: 'moment',
    change: 'always',
    nullable: true,
  };
  expect(toInput(moment, '2027-01-02 10:20:30-03:00')).toBe('2027-01-02T10:20:30');
  expect(toInput({ ...moment, kind: 'date' }, '2027-01-02')).toBe('2027-01-02');
  expect(fromInput(moment, '2027-01-02T11:00', '2027-01-02 10:20:30-03:00')).toBe(
    '2027-01-02T11:00-03:00',
  );
  expect(fromInput(moment, '')).toBeNull();
  // The same values are not a change.
  expect(
    changeOf(fields, {
      do: 'update',
      record: rows[0],
      texts: { region: 'south', amount: '10.50' },
    }),
  ).toBeNull();
  expect(
    whereOf(
      { place: 'region', other: 'amount' },
      [
        { key: 'place', label: 'Place', type: 'select', multiple: true },
        { key: 'other', label: 'Other', type: 'text' },
      ] as never,
      { place: 'a,b' },
    ),
  ).toEqual({ region: ['a', 'b'] });
  expect(askedOf({ page: 2, where: { region: ['a', 'b'] } })).toBe(
    'page=2&where%5Bregion%5D%5B%5D=a&where%5Bregion%5D%5B%5D=b',
  );
});
