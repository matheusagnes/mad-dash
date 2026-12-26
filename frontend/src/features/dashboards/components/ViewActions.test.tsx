import { screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeAll, describe, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { PHONE } from '@/lib/use-media-query';
import { renderWithProviders } from '../__tests__/test-utils';
import { ViewActions } from './ViewActions';
beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});
const noop = () => {};
function renderActions(overrides: Partial<Parameters<typeof ViewActions>[0]> = {}) {
  return renderWithProviders(
    <ViewActions
      dashboardUlid="dashboard"
      published
      canEdit
      onShare={noop}
      onSubscribe={noop}
      onEmbed={noop}
      onExport={noop}
      onPresent={noop}
      onTv={noop}
      onCopyAddress={noop}
      onRefresh={noop}
      refreshing={false}
      fileProgress={null}
      onCancelFile={noop}
      {...overrides}
    />,
  );
}

describe('dashboard reading actions', () => {
  it('keeps refresh and sharing visible, and groups distribution, downloads and history', async () => {
    const user = userEvent.setup();
    const onShare = vi.fn();
    const onSubscribe = vi.fn();
    renderActions({ onShare, onSubscribe });
    await user.click(screen.getByRole('button', { name: 'Compartilhar' }));
    expect(onShare).toHaveBeenCalledOnce();
    expect(screen.queryByRole('button', { name: 'Assinaturas' })).not.toBeInTheDocument();
    expect(screen.getByRole('link', { name: /Editar/ })).toHaveAttribute(
      'href',
      '/dashboards/dashboard/edit',
    );
    await user.click(screen.getByRole('button', { name: 'Mais ações' }));
    expect(
      (await screen.findAllByRole('menuitem')).map((item) => item.textContent?.trim()),
    ).toEqual([
      'Assinaturas',
      'Incorporar',
      'Exportar Excel',
      'Exportar PDF',
      'Copiar link com os filtros',
      'Modo TV',
      'Versões',
    ]);
    expect(screen.getByText('Baixar o painel')).toBeInTheDocument();
    expect(screen.getByRole('menuitem', { name: 'Versões' })).toHaveAttribute(
      'href',
      '/dashboards/dashboard/versions',
    );
    await user.click(screen.getByRole('menuitem', { name: 'Assinaturas' }));
    expect(onSubscribe).toHaveBeenCalledOnce();
  });
  it('preserves reader exports and history without offering write operations', async () => {
    const user = userEvent.setup();
    renderActions({ canEdit: false });
    expect(screen.queryByRole('link', { name: /Editar/ })).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Compartilhar' })).not.toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Mais ações' }));
    expect(
      (await screen.findAllByRole('menuitem')).map((item) => item.textContent?.trim()),
    ).toEqual([
      'Exportar Excel',
      'Exportar PDF',
      'Copiar link com os filtros',
      'Modo TV',
      'Versões',
    ]);
  });
  it('hides embedding until a publication exists and supports keyboard export', async () => {
    const user = userEvent.setup();
    const onExport = vi.fn();
    renderActions({ published: false, onExport });
    screen.getByRole('button', { name: 'Mais ações' }).focus();
    await user.keyboard('{Enter}');
    expect(screen.queryByRole('menuitem', { name: 'Incorporar' })).not.toBeInTheDocument();
    await user.keyboard('{ArrowDown}{Enter}');
    expect(onExport).toHaveBeenCalledExactlyOnceWith('xlsx');
    expect(screen.getByRole('button', { name: 'Mais ações' })).toHaveFocus();
  });
  it('prevents duplicate refresh, makes one file at a time and keeps its cancellation outside the menu', async () => {
    const user = userEvent.setup();
    const onCancelFile = vi.fn();
    renderActions({
      refreshing: true,
      fileProgress: { kind: 'Excel', done: 2, total: 5 },
      onCancelFile,
    });
    expect(screen.getByRole('button', { name: 'Atualizando resultados…' })).toBeDisabled();
    expect(screen.getByRole('status')).toHaveTextContent('Gerando Excel… 2 de 5');
    await user.click(within(screen.getByRole('status')).getByRole('button'));
    expect(onCancelFile).toHaveBeenCalledOnce();
    await user.click(screen.getByRole('button', { name: 'Mais ações' }));
    for (const name of ['Exportar PDF', 'Exportar Excel']) {
      expect(screen.getByRole('menuitem', { name })).toHaveAttribute('aria-disabled', 'true');
    }
  });
  it('keeps the editor inside of the menu on a phone', async () => {
    const user = userEvent.setup();
    vi.stubGlobal('matchMedia', (query: string) => ({
      matches: query === PHONE,
      addEventListener: noop,
      removeEventListener: noop,
    }));
    renderActions({ canDistribute: false, canDownload: false, hasVersions: false });
    expect(screen.queryByRole('link', { name: /Editar/ })).not.toBeInTheDocument();
    const more = screen.getByRole('button', { name: 'Mais ações' });
    expect(more).not.toHaveClass('hidden');
    await user.click(more);
    expect(await screen.findByRole('menuitem', { name: 'Editar' })).toHaveAttribute(
      'href',
      '/dashboards/dashboard/edit',
    );
    vi.unstubAllGlobals();
  });
});
