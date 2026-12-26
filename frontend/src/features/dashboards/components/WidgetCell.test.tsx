// A cell must render from the SAME document its canvas is drawing. The editor
// draws the draft layout, so its cells ask for ?mode=draft — without it a
// widget added since the last publish is drawn and then 404s, because the
// server resolves its spec from a published snapshot it is not part of.
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import ptBR from '@/app/i18n/pt-BR.json';
import i18n from '@/app/i18n';
import { useUiStore } from '@/app/ui-store';
import { useChatStore } from '@/features/assistant/chat-store';
import { setupTestServer } from '@/test/msw';
import { DASH_ULID, layoutItem } from '../__tests__/fixtures';
import { renderWithProviders } from '../__tests__/test-utils';
import { useEditorStore } from '../editor-store';
import { widgetKeys } from '../queries';
import { WidgetCell } from './WidgetCell';

const navigate = vi.fn();
vi.mock('react-router', async (importOriginal) => {
  const actual = await importOriginal<typeof import('react-router')>();
  return { ...actual, useNavigate: () => navigate };
});

const server = setupTestServer();

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

beforeEach(() => {
  navigate.mockReset();
  useEditorStore.setState({ filterValues: {} });
  useUiStore.setState({ assistantOpen: false });
  useChatStore.setState({ context: null, prefillText: null });
});

/** Records every render URL and answers with a minimal table block. */
function captureRenderUrls(meta: Record<string, unknown> = {}): URL[] {
  const seen: URL[] = [];
  server.use(
    http.get('*/api/v1/widgets/:ulid/render', ({ request }) => {
      seen.push(new URL(request.url));
      return HttpResponse.json({
        data: {
          widget: { ulid: 'w1', name: 'Vendas', kind: 'sql' },
          block: {
            type: 'table',
            columns: [{ key: 'country', label: 'País' }],
            rows: [{ country: 'BR' }],
          },
          columns: [],
        },
        meta,
      });
    }),
  );
  return seen;
}

describe('WidgetCell render source', () => {
  it('asks for the draft in edit mode', async () => {
    const seen = captureRenderUrls();
    renderWithProviders(
      <WidgetCell item={layoutItem('w1')} dashUlid={DASH_ULID} filterDefs={[]} editMode />,
    );

    await waitFor(() => expect(seen).toHaveLength(1));
    expect(seen[0].searchParams.get('dash')).toBe(DASH_ULID);
    expect(seen[0].searchParams.get('mode')).toBe('draft');
    expect(await screen.findByText('Vendas')).toBeInTheDocument();
  });

  it('sends no mode in view mode (the server resolves the document)', async () => {
    const seen = captureRenderUrls();
    renderWithProviders(
      <WidgetCell item={layoutItem('w1')} dashUlid={DASH_ULID} filterDefs={[]} editMode={false} />,
    );

    await waitFor(() => expect(seen).toHaveLength(1));
    expect(seen[0].searchParams.get('dash')).toBe(DASH_ULID);
    expect(seen[0].searchParams.has('mode')).toBe(false);
  });
});

describe('widgetKeys.render', () => {
  it('separates the draft and published renders of one widget', () => {
    expect(widgetKeys.render('w1', 'k', DASH_ULID, 'draft')).not.toEqual(
      widgetKeys.render('w1', 'k', DASH_ULID),
    );
  });

  it('keeps ["widgets", ulid, "render"] as a prefix for assistant invalidation', () => {
    for (const key of [
      widgetKeys.render('w1', 'k', DASH_ULID, 'draft'),
      widgetKeys.render('w1', 'k', DASH_ULID),
      widgetKeys.render('w1', 'k'),
    ]) {
      expect(key.slice(0, 3)).toEqual(['widgets', 'w1', 'render']);
    }
  });
});

describe('WidgetCell age of the data', () => {
  it('says only of when the data is', async () => {
    const at = new Date();
    at.setHours(8, 50, 0, 0);
    captureRenderUrls({ materializedAt: at.toISOString(), rollup: { name: 'vendas_dia' } });
    renderWithProviders(
      <WidgetCell item={layoutItem('w1')} dashUlid={DASH_ULID} filterDefs={[]} editMode={false} />,
    );
    expect(await screen.findByText('Dados de 08:50')).toBeInTheDocument();
    expect(screen.queryByText(/pré-agreg|vendas_dia/)).not.toBeInTheDocument();
  });
});

describe('WidgetCell errors', () => {
  it('names the permission problem when the cell answers 403', async () => {
    // Granular permissions: the dashboard is legitimately visible, but this
    // one widget reads from a data source the user was not granted.
    server.use(
      http.get('*/api/v1/widgets/:ulid/render', () =>
        HttpResponse.json(
          { error: { code: 'auth.forbidden', message: 'You do not have access.' } },
          { status: 403 },
        ),
      ),
    );

    renderWithProviders(
      <WidgetCell item={layoutItem('w1')} dashUlid={DASH_ULID} filterDefs={[]} editMode={false} />,
    );

    expect(await screen.findByText('Sem acesso a esta fonte de dados.')).toBeInTheDocument();
    // Retrying could only fail again.
    expect(screen.queryByRole('button', { name: 'Tentar novamente' })).not.toBeInTheDocument();
  });

  it('keeps the retry affordance for an ordinary render failure', async () => {
    server.use(
      http.get('*/api/v1/widgets/:ulid/render', () =>
        HttpResponse.json(
          { error: { code: 'query.failed', message: 'no such table: orders' } },
          { status: 422 },
        ),
      ),
    );

    renderWithProviders(
      <WidgetCell item={layoutItem('w1')} dashUlid={DASH_ULID} filterDefs={[]} editMode={false} />,
    );

    expect(await screen.findByText(ptBR.errors.query.failed)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Tentar novamente' })).toBeInTheDocument();
  });
});

describe('WidgetCell toolbar', () => {
  it('offers edit + ask in the EDITOR, alongside remove', async () => {
    captureRenderUrls();
    renderWithProviders(
      <WidgetCell item={layoutItem('w1')} dashUlid={DASH_ULID} filterDefs={[]} editMode />,
    );
    await screen.findByText('Vendas');

    expect(screen.getByRole('button', { name: 'Editar análise' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Perguntar ao assistente' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Remover do painel' })).toBeInTheDocument();
  });

  it('navigates to the widget builder from the editor', async () => {
    captureRenderUrls();
    renderWithProviders(
      <WidgetCell item={layoutItem('w1')} dashUlid={DASH_ULID} filterDefs={[]} editMode />,
    );
    await screen.findByText('Vendas');

    await userEvent.click(screen.getByRole('button', { name: 'Editar análise' }));
    expect(navigate).toHaveBeenCalledWith('/widgets/w1/edit');
  });

  it('offers ask (but not edit) in VIEW mode', async () => {
    captureRenderUrls();
    renderWithProviders(
      <WidgetCell item={layoutItem('w1')} dashUlid={DASH_ULID} filterDefs={[]} editMode={false} />,
    );
    await screen.findByText('Vendas');

    expect(screen.getByRole('button', { name: 'Perguntar ao assistente' })).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Editar análise' })).not.toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Atualizar' })).toBeInTheDocument();
  });

  it('opens the dock, focuses the widget and prefills the composer', async () => {
    captureRenderUrls();
    renderWithProviders(
      <WidgetCell item={layoutItem('w1')} dashUlid={DASH_ULID} filterDefs={[]} editMode={false} />,
    );
    await screen.findByText('Vendas');

    await userEvent.click(screen.getByRole('button', { name: 'Perguntar ao assistente' }));

    expect(useUiStore.getState().assistantOpen).toBe(true);
    expect(useChatStore.getState().context?.widgetUlid).toBe('w1');
    expect(useChatStore.getState().prefillText).toBe('Sobre a análise "Vendas": ');
  });

  it('falls back to the ulid when the render has not named the widget yet', async () => {
    server.use(
      http.get('*/api/v1/widgets/:ulid/render', () =>
        HttpResponse.json({
          data: {
            widget: { ulid: 'w1', kind: 'sql' },
            block: { type: 'table', columns: [], rows: [] },
            columns: [],
          },
          meta: {},
        }),
      ),
    );
    renderWithProviders(
      <WidgetCell item={layoutItem('w1')} dashUlid={DASH_ULID} filterDefs={[]} editMode={false} />,
    );

    const ask = await screen.findByRole('button', { name: 'Perguntar ao assistente' });
    await userEvent.click(ask);
    expect(useChatStore.getState().prefillText).toBe('Sobre a análise "w1": ');
  });

  it('keeps the toolbar inside .wcell-actions so a click never starts a drag', async () => {
    captureRenderUrls();
    const { container } = renderWithProviders(
      <WidgetCell item={layoutItem('w1')} dashUlid={DASH_ULID} filterDefs={[]} editMode />,
    );
    await screen.findByText('Vendas');

    const toolbar = container.querySelector('.wcell-actions');
    expect(toolbar).not.toBeNull();
    // ask / edit / remove / data information + card style + touch overflow
    expect(toolbar?.querySelectorAll('button')).toHaveLength(6);
    expect(within(toolbar as HTMLElement).getByLabelText('Estilo do cartão')).toBeInTheDocument();
  });
});

describe('WidgetCell comments', () => {
  it('opens them from its toolbar, and says in the title that there are some', async () => {
    captureRenderUrls();
    const onComment = vi.fn();
    const cell = (comments?: number) => (
      <WidgetCell
        item={layoutItem('w1')}
        dashUlid={DASH_ULID}
        filterDefs={[]}
        editMode={false}
        comments={comments}
        onComment={onComment}
      />
    );
    const { container, unmount } = renderWithProviders(cell());
    await screen.findByText('Vendas');
    // Over the corner of a table it would be on the button of the next page.
    const button = screen.getByRole('button', { name: 'Comentar aqui' });
    expect(container.querySelector('.wcell-actions')).toContainElement(button);
    await userEvent.click(button);
    expect(onComment).toHaveBeenCalledTimes(1);

    unmount();
    renderWithProviders(cell(2));
    const marks = await screen.findAllByRole('button', { name: '2 conversas aqui' });
    expect(marks).toHaveLength(2);
    await userEvent.click(marks[1]);
    expect(onComment).toHaveBeenCalledTimes(2);
  });
});

/**
 * On a hover-capable device the toolbar is a strip of icon buttons revealed on
 * hover. TOUCH has no hover, so an earlier pass pinned the strip permanently
 * open — and six 44px targets then sat on top of the card title (4 of the 7
 * demo cells at 390px). The strip therefore collapses into ONE overflow menu
 * there. jsdom has no layout engine, so what is asserted is the MECHANISM: the
 * two forms are the same action list, exactly one of them is displayed per
 * form factor, and the title row reserves the corner the visible one occupies.
 */
describe('WidgetCell toolbar on touch', () => {
  it('opens the menu of the numbers, which stays when the button has the focus again', async () => {
    captureRenderUrls({
      points: { groups: [], whole: true, parts: true, by: [{ field: 'city', label: 'Cidade' }] },
    });
    renderWithProviders(
      <WidgetCell item={layoutItem('w1')} dashUlid={DASH_ULID} filterDefs={[]} editMode={false} />,
    );
    await screen.findByText('Vendas');
    const more = screen.getByRole('button', { name: 'Mais ações' });
    await userEvent.click(more);
    await userEvent.click(
      await screen.findByRole('menuitem', { name: 'Explorar os números deste cartão' }),
    );
    const opened = await screen.findByRole('dialog', { hidden: true });
    await waitFor(() => expect(screen.queryByRole('menu')).not.toBeInTheDocument());
    expect(opened).toBeInTheDocument();
    expect(opened).toContainElement(document.activeElement as HTMLElement);
    await userEvent.keyboard('{Escape}');
    expect(more).toHaveFocus();
  });

  const TOUCH_ONLY = '[@media(hover:none)]:hidden';

  it('offers every action twice — as a button and as a menu item', async () => {
    captureRenderUrls();
    const { container } = renderWithProviders(
      <WidgetCell item={layoutItem('w1')} dashUlid={DASH_ULID} filterDefs={[]} editMode={false} />,
    );
    await screen.findByText('Vendas');

    const toolbar = container.querySelector('.wcell-actions') as HTMLElement;
    // The icon buttons are the hover form: every one of them is hidden where
    // there is no hover.
    const iconButtons = [...toolbar.querySelectorAll('button')].filter((button) =>
      button.className.includes(TOUCH_ONLY),
    );
    expect(iconButtons.map((button) => button.getAttribute('aria-label'))).toEqual([
      'Perguntar ao assistente',
      'Atualizar',
      'Explorar a partir desta análise',
      'Informações dos dados',
    ]);

    // …and the overflow trigger is the touch form: hidden the rest of the time.
    const menu = within(toolbar).getByRole('button', { name: 'Mais ações' });
    expect(menu.className).toContain('hidden');
    expect(menu.className).toContain('[@media(hover:none)]:grid');

    // Same actions behind it, with a word next to each glyph.
    await userEvent.click(menu);
    const items = await screen.findAllByRole('menuitem');
    expect(items.map((item) => item.textContent)).toEqual([
      'Perguntar ao assistente',
      'Atualizar',
      'Explorar a partir desta análise',
      'Informações dos dados',
    ]);
  });

  it('runs the same handler from the menu as from the button', async () => {
    captureRenderUrls();
    const { container } = renderWithProviders(
      <WidgetCell item={layoutItem('w1')} dashUlid={DASH_ULID} filterDefs={[]} editMode={false} />,
    );
    await screen.findByText('Vendas');

    const toolbar = container.querySelector('.wcell-actions') as HTMLElement;
    await userEvent.click(within(toolbar).getByRole('button', { name: 'Mais ações' }));
    await userEvent.click(
      await screen.findByRole('menuitem', { name: 'Explorar a partir desta análise' }),
    );

    expect(navigate).toHaveBeenCalledWith('/explore?widget=w1');
  });

  it('reserves the corner the toolbar occupies so the title keeps its line', async () => {
    captureRenderUrls();
    const { container } = renderWithProviders(
      <WidgetCell item={layoutItem('w1')} dashUlid={DASH_ULID} filterDefs={[]} editMode={false} />,
    );
    const title = await screen.findByText('Vendas');

    // View mode parks one button (the overflow trigger) in the corner.
    expect(title.parentElement?.className).toContain('[@media(hover:none)]:pe-14');
    expect(container.querySelector('.wcell-actions')).not.toBeNull();
  });

  it('reserves room for two buttons in edit mode, where card style stays out', async () => {
    captureRenderUrls();
    renderWithProviders(
      <WidgetCell item={layoutItem('w1')} dashUlid={DASH_ULID} filterDefs={[]} editMode />,
    );
    const title = await screen.findByText('Vendas');

    // The card-style panel cannot become a menu item, so it keeps its button
    // on both form factors — hence a wider reservation.
    expect(title.parentElement?.className).toContain('[@media(hover:none)]:pe-[6.5rem]');
    expect(screen.getByLabelText('Estilo do cartão').className).not.toContain(TOUCH_ONLY);
  });
});

describe('widget result information', () => {
  it('opens timestamps by keyboard without implying that publication updated the data', async () => {
    captureRenderUrls({
      generatedAt: '2026-09-09T08:00:00Z',
      materializedAt: '2026-09-08T08:00:00Z',
      cache: 'hit',
    });
    const user = userEvent.setup();
    renderWithProviders(
      <WidgetCell item={layoutItem('w1')} dashUlid={DASH_ULID} filterDefs={[]} editMode={false} />,
    );
    (await screen.findByRole('button', { name: 'Informações dos dados' })).focus();
    await user.keyboard('{Enter}');
    const dialog = await screen.findByRole('dialog', { name: 'Informações dos dados' });
    expect(within(dialog).getByText(/Resultado calculado em/)).toBeInTheDocument();
    expect(within(dialog).getByText(/Cópia dos dados de/)).toBeInTheDocument();
    expect(within(dialog).getByText('Resultado em cache')).toBeInTheDocument();
    expect(
      within(dialog).getByText(/não confirmam quando o sistema de origem recebeu dados/),
    ).toBeInTheDocument();
  });
  it('states when the result has no calculation timestamp', async () => {
    captureRenderUrls();
    const user = userEvent.setup();
    renderWithProviders(
      <WidgetCell item={layoutItem('w1')} dashUlid={DASH_ULID} filterDefs={[]} editMode={false} />,
    );
    await user.click(await screen.findByRole('button', { name: 'Informações dos dados' }));
    expect(
      await screen.findByText('O resultado não informou o horário do cálculo.'),
    ).toBeInTheDocument();
  });
});
