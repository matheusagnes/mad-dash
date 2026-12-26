/**
 * The model editor's save guard.
 *
 * Its whole value is being SILENT unless an edit actually removes something
 * that is in use — a governance prompt that cries wolf gets clicked through
 * on reflex — so most of these cases assert that it saves straight away.
 */
import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, describe, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import { brokenRefs, useDatasetSaveGuard } from '../components/DatasetSaveGuard';
import type { LineageDatasetUsage } from '../types';
import { DATASET_ULID, renderWithProviders, WIDGET_ULID } from './test-utils';

const server = setupTestServer();
const USAGE = `*/api/v1/lineage/datasets/${DATASET_ULID}/usage`;

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

const widgetRef = {
  id: `widget:${WIDGET_ULID}`,
  type: 'widget' as const,
  ulid: WIDGET_ULID,
  name: 'Receita por país',
  href: `/widgets/${WIDGET_ULID}/edit`,
  meta: {},
};

const usage: LineageDatasetUsage = {
  fields: { country: [widgetRef], status: [] },
  metrics: { revenue: [widgetRef] },
  segments: {},
};

describe('brokenRefs', () => {
  it('is empty when the definition still declares everything in use', () => {
    const definition = {
      fields: [{ name: 'country' }, { name: 'status' }],
      metrics: [{ name: 'revenue' }],
    };

    expect(brokenRefs(definition, usage)).toEqual([]);
  });

  it('is empty when the edit only ADDS', () => {
    const definition = {
      fields: [{ name: 'country' }, { name: 'status' }, { name: 'city' }],
      metrics: [{ name: 'revenue' }, { name: 'orders' }],
    };

    expect(brokenRefs(definition, usage)).toEqual([]);
  });

  it('ignores an unused reference that disappears', () => {
    const definition = { fields: [{ name: 'country' }], metrics: [{ name: 'revenue' }] };

    // `status` is declared by the dataset but no widget reads it.
    expect(brokenRefs(definition, usage)).toEqual([]);
  });

  it('reports a removed field and a removed metric that are in use', () => {
    const broken = brokenRefs({ fields: [], metrics: [] }, usage);

    expect(broken).toEqual([
      { kind: 'field', name: 'country', change: 'removed', usedBy: [widgetRef] },
      { kind: 'metric', name: 'revenue', change: 'removed', usedBy: [widgetRef] },
    ]);
  });

  it('treats a rename as a removal — the old name is what widgets reference', () => {
    const definition = { fields: [{ name: 'pais' }], metrics: [{ name: 'revenue' }] };

    expect(brokenRefs(definition, usage).map((entry) => entry.name)).toEqual(['country']);
  });

  it('reports a segment in use that has other conditions, and not one with another label', () => {
    const of = (label: string, value: string) => ({
      fields: [{ name: 'country' }],
      metrics: [{ name: 'revenue' }],
      segments: [{ name: 'active', label, filter: [{ field: 'country', op: '=', value }] }],
    });
    const used = { ...usage, segments: { active: [widgetRef] } };

    expect(brokenRefs(of('Other', 'BR'), used, of('Active', 'BR'))).toEqual([]);
    expect(brokenRefs(of('Active', 'US'), used, of('Active', 'BR'))).toEqual([
      { kind: 'segment', name: 'active', change: 'changed', usedBy: [widgetRef] },
    ]);
    expect(brokenRefs({ ...of('', ''), segments: [] }, used)).toEqual([
      { kind: 'segment', name: 'active', change: 'removed', usedBy: [widgetRef] },
    ]);
  });

  it('never fires before the usage map has loaded', () => {
    expect(brokenRefs({ fields: [], metrics: [] }, undefined)).toEqual([]);
  });

  it('survives a malformed definition', () => {
    expect(brokenRefs(null, usage)).toHaveLength(2);
    expect(brokenRefs({ fields: 'nope', metrics: [{ nope: 1 }] }, usage)).toHaveLength(2);
  });
});

/** Minimal host: a save button wired exactly the way the editor wires it. */
function Host({ definition, onSave }: { definition: unknown; onSave: () => void }) {
  const guard = useDatasetSaveGuard(DATASET_ULID);

  return (
    <>
      <button type="button" disabled={!guard.ready} onClick={() => guard.run(definition, onSave)}>
        Salvar
      </button>
      {guard.dialog}
    </>
  );
}

describe('useDatasetSaveGuard', () => {
  it('saves straight away when nothing in use disappears', async () => {
    server.use(http.get(USAGE, () => HttpResponse.json({ data: usage })));
    const onSave = vi.fn();

    renderWithProviders(
      <Host
        definition={{ fields: [{ name: 'country' }], metrics: [{ name: 'revenue' }] }}
        onSave={onSave}
      />,
    );

    await userEvent.click(screen.getByRole('button', { name: 'Salvar' }));

    expect(onSave).toHaveBeenCalledTimes(1);
    expect(screen.queryByTestId('dataset-save-guard')).not.toBeInTheDocument();
  });

  it('warns, names the widgets, and lets the editor cancel', async () => {
    server.use(http.get(USAGE, () => HttpResponse.json({ data: usage })));
    const onSave = vi.fn();

    renderWithProviders(<Host definition={{ fields: [], metrics: [] }} onSave={onSave} />);

    // Wait for the usage map before clicking — the guard is only as good as
    // the data it has.
    await waitFor(() => expect(screen.getByRole('button', { name: 'Salvar' })).toBeEnabled());
    await userEvent.click(screen.getByRole('button', { name: 'Salvar' }));

    await waitFor(() => expect(screen.getByTestId('dataset-save-guard')).toBeInTheDocument());
    expect(screen.getByText(/Campo “country”/)).toBeInTheDocument();
    expect(screen.getByText(/Métrica “revenue”/)).toBeInTheDocument();
    expect(screen.getAllByRole('link', { name: 'Receita por país' })[0]).toHaveAttribute(
      'href',
      `/widgets/${WIDGET_ULID}/edit`,
    );
    expect(onSave).not.toHaveBeenCalled();

    await userEvent.click(screen.getByRole('button', { name: 'Cancelar' }));
    expect(onSave).not.toHaveBeenCalled();
  });

  it('saves anyway when the editor confirms', async () => {
    server.use(http.get(USAGE, () => HttpResponse.json({ data: usage })));
    const onSave = vi.fn();

    renderWithProviders(<Host definition={{ fields: [], metrics: [] }} onSave={onSave} />);

    await waitFor(() => expect(screen.getByRole('button', { name: 'Salvar' })).toBeEnabled());
    await userEvent.click(screen.getByRole('button', { name: 'Salvar' }));
    await waitFor(() => expect(screen.getByTestId('dataset-save-guard')).toBeInTheDocument());

    await userEvent.click(screen.getByRole('button', { name: 'Salvar mesmo assim' }));

    await waitFor(() => expect(onSave).toHaveBeenCalledTimes(1));
  });
});
