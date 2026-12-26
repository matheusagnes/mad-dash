import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, expect, it, vi } from 'vitest';
import '@/app/i18n';
import { datasetsApi } from '../api';
import { FieldList } from '../components/FieldList';
import { emptyDraft, useModelStore } from '../model-store';

const table = {
  name: 'orders',
  type: 'table' as const,
  columns: [
    { name: 'due', type: 'varchar(10)' },
    { name: 'details', type: 'jsonb' },
    { name: 'paid', type: 'boolean' },
  ],
};

function show(datasetUlid: string | null = 'model') {
  const field = (name: string, type: 'string' | 'boolean') => ({
    name,
    label: name,
    type,
    table: 'o',
    column: name,
  });
  useModelStore.setState({
    datasetUlid,
    mode: 'tables',
    definition: {
      ...emptyDraft(),
      primary: 'o',
      tables: [{ alias: 'o', name: 'orders' }],
      fields: [
        { ...field('due', 'string'), semanticType: 'identifier' },
        field('details', 'string'),
        field('paid', 'boolean'),
      ],
    },
  });
  render(
    <QueryClientProvider client={new QueryClient()}>
      <FieldList schemaTables={[table as never]} expressionIssue={null} />
    </QueryClientProvider>,
  );
}

const fields = () => useModelStore.getState().definition.fields;

beforeEach(() => vi.restoreAllMocks());

it('reads a text as a day, and goes back', async () => {
  show();
  const how = screen.getByLabelText('How to read due');
  await userEvent.selectOptions(how, 'date|dmy');
  // What it meant was for a text.
  expect(fields()[0]).toEqual({
    name: 'due',
    label: 'due',
    type: 'date',
    read: 'dmy',
    table: 'o',
    column: 'due',
  });
  await userEvent.selectOptions(how, '');
  expect(fields()[0]).not.toHaveProperty('read');
  expect(fields()[0]?.type).toBe('string');
  expect(screen.queryByLabelText('How to read paid')).toBeNull();
});

it('says how many of the first values it could not read', async () => {
  const preview = vi.spyOn(datasetsApi, 'preview').mockResolvedValue({
    data: {
      columns: ['as_written', 'due'],
      rows: [
        ['05/01/2026', '2026-01-05'],
        ['31/02/2026', null],
        ['  ', null],
        ['<img src=x onerror=alert(1)>', null],
      ],
    },
    meta: {},
  });
  show();
  await userEvent.selectOptions(screen.getByLabelText('How to read due'), 'date|dmy');
  expect(await screen.findByText(/^Not read: 2 of the first 3 values/)).toHaveTextContent(
    '31/02/2026 · <img src=x',
  );
  expect(document.querySelector('img')).toBeNull();
  expect(preview.mock.calls[0]?.[1]).toMatchObject({ dimensions: ['as_written', 'due'] });
  expect(preview.mock.calls[0]?.[2]?.fields).toContainEqual({
    name: 'as_written',
    label: 'as_written',
    type: 'string',
    table: 'o',
    column: 'due',
  });
});

it('opens a document into fields', async () => {
  const preview = vi.spyOn(datasetsApi, 'preview').mockResolvedValue({
    data: {
      columns: ['x'],
      rows: [['{"city":"Porto","lines":2,"<img src=x onerror=alert(1)>":1}']],
    },
    meta: {},
  });
  show();
  await userEvent.selectOptions(screen.getByLabelText('How to read details'), 'inside');
  await userEvent.click(await screen.findByLabelText(/lines/));
  await userEvent.type(screen.getByLabelText('Path of the field'), 'address.zip');
  await userEvent.click(screen.getByRole('button', { name: 'Add fields' }));

  expect(preview.mock.calls[0]?.[1]).toMatchObject({ dimensions: ['document_text'], metrics: [] });
  expect(document.querySelector('img')).toBeNull();
  await waitFor(() => expect(fields()).toHaveLength(5));
  expect(fields().slice(3)).toEqual([
    {
      name: 'details_lines',
      label: 'Lines',
      type: 'number',
      table: 'o',
      column: 'details',
      path: 'lines',
    },
    {
      name: 'details_address_zip',
      label: 'Zip',
      type: 'string',
      table: 'o',
      column: 'details',
      path: 'address.zip',
    },
  ]);
  expect(screen.getByText('details › lines')).toBeInTheDocument();
});

it('takes a path by hand before the model is saved, and refuses a wrong one', async () => {
  show(null);
  await userEvent.selectOptions(screen.getByLabelText('How to read details'), 'inside');
  expect(screen.getByText(/Save the model/)).toBeInTheDocument();
  await userEvent.type(screen.getByLabelText('Path of the field'), "a'b");
  expect(screen.getByRole('button', { name: 'Add fields' })).toBeDisabled();
});
