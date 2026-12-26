/** The assistant changes the SQL only when somebody takes it, and the names that a SELECT reads. */
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, describe, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { ApiError } from '@/lib/http';
import { setupTestServer } from '@/test/msw';
import { draftSpec, useBuilderStore } from '../../builder-store';
import { readName } from './SqlReads';
import { SqlTools } from './SqlTools';

const server = setupTestServer();
beforeAll(async () => void (await i18n.changeLanguage('pt-BR')));
const t = (key: string) => i18n.t(`sql:${key}`);

function tools(value: string, error: unknown = null) {
  const asked: unknown[] = [];
  server.use(
    http.post('*/api/v1/datasources/:ulid/draft', async ({ request }) => {
      asked.push(await request.json());
      return HttpResponse.json({ data: { sql: 'SELECT 1\n<img src=x onerror=alert(1)>' } });
    }),
  );
  const onChange = vi.fn();
  render(
    <QueryClientProvider client={new QueryClient()}>
      <SqlTools
        value={value}
        onChange={onChange}
        engine="pgsql"
        dataSourceUlid="01jz0000000000000000000009"
        error={error}
      />
    </QueryClientProvider>,
  );
  return { asked, onChange };
}

describe('SqlTools', () => {
  it('shows what changes and waits for the person', async () => {
    const { asked, onChange } = tools('SELECT 1\nFROM t');
    await userEvent.click(screen.getByRole('button', { name: t('assistant.open') }));
    await userEvent.type(screen.getByLabelText(t('assistant.ask')), 'only the number');
    await userEvent.click(screen.getByRole('button', { name: t('assistant.write') }));
    const changes = await screen.findByRole('region', { name: t('assistant.changes') });
    expect(
      within(changes)
        .getAllByRole('listitem')
        .map((line) => line.textContent),
    ).toEqual([
      ' SELECT 1',
      `${t('assistant.removed')}: -FROM t`,
      `${t('assistant.added')}: +<img src=x onerror=alert(1)>`,
    ]);
    expect(document.querySelector('img')).toBeNull();
    expect(asked).toEqual([{ sql: 'SELECT 1\nFROM t', ask: 'only the number' }]);
    expect(onChange).not.toHaveBeenCalled();
    await userEvent.click(screen.getByRole('button', { name: t('assistant.accept') }));
    expect(onChange).toHaveBeenCalledWith('SELECT 1\n<img src=x onerror=alert(1)>');
  });

  it('sends the error of the last run, and nothing changes when it is thrown away', async () => {
    const error = new ApiError(422, 'query.failed', 'failed', {
      driverMessage: 'column "x" does not exist',
    });
    const { asked, onChange } = tools('SELECT x', error);
    await userEvent.click(screen.getByRole('button', { name: t('assistant.fixOpen') }));
    await userEvent.click(screen.getByRole('button', { name: t('assistant.fix') }));
    await screen.findByRole('region', { name: t('assistant.changes') });
    expect(asked).toEqual([{ sql: 'SELECT x', error: 'column "x" does not exist' }]);
    await userEvent.click(screen.getByRole('button', { name: t('assistant.discard') }));
    expect(onChange).not.toHaveBeenCalled();
  });
});

describe('readName', () => {
  it('is a name that SQL can have and nothing else has', () => {
    expect(readName('Vendas por Região (2026)', [])).toBe('vendas_por_regiao_2026');
    expect(readName('2026', [])).toBe('m_2026');
    expect(readName('日本', ['source'])).toBe('source_2');
    expect(readName('Vendas', ['vendas', 'vendas_2'])).toBe('vendas_3');
  });
});

describe('what a SELECT reads and answers', () => {
  it('is in the spec, with the labels until the columns are others', () => {
    const { init, setReads, markRun } = useBuilderStore.getState();
    init({
      kind: 'sql',
      spec: {
        sql: 'SELECT d0 FROM :sales',
        params: [],
        display: { type: 'table', style: {} },
        map: { columns: [{ key: 'd0', label: 'Região' }] },
      },
    });
    setReads([{ name: 'sales', model: '01jz0000000000000000000001' }]);
    markRun('SELECT d0 FROM :sales', [{ name: 'd0', type: 'string' }]);
    const spec = () => draftSpec(useBuilderStore.getState().draft);
    expect(spec()).toMatchObject({
      reads: [{ name: 'sales', model: '01jz0000000000000000000001' }],
      columns: [{ name: 'd0', type: 'string' }],
      map: { columns: [{ key: 'd0', label: 'Região' }] },
    });
    markRun('SELECT a FROM :sales', [{ name: 'a', type: 'json' }]);
    expect(spec().columns).toBeUndefined();
    expect(spec().map?.columns).toBeUndefined();
  });
});
