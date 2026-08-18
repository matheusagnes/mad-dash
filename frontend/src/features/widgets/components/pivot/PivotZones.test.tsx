/**
 * PivotZones (jsdom): a metric landing in Valores renders the `Σ label · agg`
 * row (fx badge for named metrics), and a zone at its server cap dims to 40%
 * with the reason while a compatible item drags.
 */
import { DndContext } from '@dnd-kit/core';
import { act, render, screen } from '@testing-library/react';
import { beforeAll, beforeEach, describe, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { makeModelDataset, DATASET_ULID } from '../../__tests__/model-fixtures';
import { useBuilderStore } from '../../builder-store';
import { catalogFromDefinition, type CatalogItem } from '../../lib/model-fields';
import { PivotZones } from './PivotZones';

const dataset = makeModelDataset();
const catalog = catalogFromDefinition(dataset.definition);
const item = (name: string): CatalogItem => {
  const found = catalog.find((c) => c.name === name);
  if (!found) throw new Error(`fixture item ${name} missing`);
  return found;
};

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

beforeEach(() => {
  useBuilderStore.getState().init({ kind: 'pivot', datasetUlid: DATASET_ULID });
});

function renderZones(props: Partial<Parameters<typeof PivotZones>[0]> = {}) {
  return render(
    <DndContext>
      <PivotZones
        dataset={dataset}
        catalog={catalog}
        activeItem={null}
        activeEntryId={null}
        onAdd={() => {}}
        {...props}
      />
    </DndContext>,
  );
}

describe('PivotZones', () => {
  it('a metric dropped into Valores renders the Σ row with agg + fx badge', () => {
    renderZones();
    act(() => {
      useBuilderStore.getState().addPivotValue('revenue');
    });
    expect(screen.getByText('Σ')).toBeInTheDocument();
    expect(screen.getByText('Revenue')).toBeInTheDocument();
    expect(screen.getByText(/· Soma/)).toBeInTheDocument();
    expect(screen.getByText('fx')).toBeInTheDocument();
  });

  it('a numeric raw field in Valores gets the sum-default row (no fx)', () => {
    renderZones();
    act(() => {
      useBuilderStore.getState().addPivotValue('total');
    });
    expect(screen.getByText('Total')).toBeInTheDocument();
    expect(screen.getByText(/· Soma/)).toBeInTheDocument();
    expect(screen.queryByText('fx')).not.toBeInTheDocument();
  });

  it('renders the subtotal toggles mapped to spec.pivot.options', () => {
    renderZones();
    expect(screen.getByLabelText('Subtotais de linha')).toBeInTheDocument();
    expect(screen.getByLabelText('Totais de linha')).toBeInTheDocument();
    expect(screen.getByLabelText('Totais de coluna')).toBeInTheDocument();
    expect(screen.getByLabelText('Total geral')).toBeInTheDocument();
  });

  it('a zone at its cap dims 40% with the reason while a field drags', () => {
    const store = useBuilderStore.getState();
    store.addPivotAxisField('rows', 'country');
    store.addPivotAxisField('rows', 'active');
    store.addPivotAxisField('rows', 'order_date');
    const { container } = renderZones({ activeItem: item('margin') });

    const rows = container.querySelector('[data-zone="rows"]');
    expect(rows?.className).toContain('opacity-40');
    expect(rows?.getAttribute('title')).toBe('Máximo de 3 campos em Linhas.');
    expect(screen.getByText('Máximo de 3 campos em Linhas.')).toBeInTheDocument();
    // Valores still accepts the numeric field — not dimmed.
    const values = container.querySelector('[data-zone="values"]');
    expect(values?.className).not.toContain('opacity-40');
  });

  it('a named metric dims BOTH axes (fields only) but not Valores', () => {
    const { container } = renderZones({ activeItem: item('revenue') });
    expect(container.querySelector('[data-zone="rows"]')?.className).toContain('opacity-40');
    expect(container.querySelector('[data-zone="cols"]')?.className).toContain('opacity-40');
    expect(container.querySelector('[data-zone="values"]')?.className).not.toContain(
      'opacity-40',
    );
  });
});
