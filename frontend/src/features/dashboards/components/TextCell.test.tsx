import { screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeAll, describe, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { renderWithProviders } from '../__tests__/test-utils';
import { TextCell } from './TextCell';
import type { TextItem } from '../types';

const card = (over: Partial<TextItem> = {}): TextItem => ({
  kind: 'text',
  id: 'n1',
  text: '## Receita\n\nTotal **por país**, com `SUM(total)`.\n\n- BR\n- US',
  variant: 'heading',
  x: 0,
  y: 0,
  w: 12,
  h: 2,
  ...over,
});

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

describe('TextCell — rendering', () => {
  it('renders markdown locally (headings, bold, code, lists)', () => {
    renderWithProviders(<TextCell item={card()} editMode={false} />);

    const body = screen.getByTestId('text-card-body');
    expect(within(body).getByRole('heading', { level: 2, name: 'Receita' })).toBeInTheDocument();
    expect(within(body).getByText('por país')).toBeInTheDocument();
    expect(within(body).getByText('SUM(total)')).toBeInTheDocument();
    expect(
      within(body)
        .getAllByRole('listitem')
        .map((li) => li.textContent),
    ).toEqual(['BR', 'US']);
  });

  it('never interprets raw HTML — the source stays text', () => {
    renderWithProviders(
      <TextCell item={card({ text: '<img src=x onerror=alert(1)>' })} editMode={false} />,
    );
    const body = screen.getByTestId('text-card-body');
    expect(body.querySelector('img')).toBeNull();
    expect(body.textContent).toContain('<img src=x onerror=alert(1)>');
  });

  it('only linkifies http(s) URLs', () => {
    renderWithProviders(
      <TextCell
        item={card({ text: '[ok](https://example.com) e [nao](javascript:alert(1))' })}
        editMode={false}
      />,
    );
    const links = screen.getByTestId('text-card-body').querySelectorAll('a');
    expect(links).toHaveLength(1);
    expect(links[0].getAttribute('href')).toBe('https://example.com');
  });

  it('says how to write in an empty card only to who may write in it', () => {
    const { unmount } = renderWithProviders(<TextCell item={card({ text: '' })} editMode />);
    expect(screen.getByText(i18n.t('dash:text.emptyHint'))).toBeInTheDocument();
    unmount();
    renderWithProviders(<TextCell item={card({ text: '' })} editMode={false} />);
    expect(screen.queryByText(i18n.t('dash:text.emptyHint'))).not.toBeInTheDocument();
  });

  it('exposes no edit affordance in view mode', () => {
    renderWithProviders(<TextCell item={card()} editMode={false} />);
    expect(screen.queryByLabelText('Editar texto')).not.toBeInTheDocument();
  });

  it('a heading card ends in a hairline rule (the cheap section separator)', () => {
    const { container } = renderWithProviders(<TextCell item={card()} editMode={false} />);
    expect(
      container.querySelector('[data-testid="text-card-body"] span[aria-hidden]'),
    ).not.toBeNull();
  });

  it('a callout card renders the shared block banner with its tone and title', () => {
    const { container } = renderWithProviders(
      <TextCell
        item={card({
          variant: 'callout',
          tone: 'warn',
          title: 'Sem metas',
          text: 'Usa a **base**.',
        })}
        editMode={false}
      />,
    );

    const banner = container.querySelector('.callout');
    expect(banner).not.toBeNull();
    expect(banner!.classList.contains('warn')).toBe(true);
    expect(within(banner as HTMLElement).getByText('Sem metas')).toBeInTheDocument();
    // Markdown still renders — it rides in as children, not as block.text.
    expect(within(banner as HTMLElement).getByText('base')).toBeInTheDocument();
    // The blocks stylesheet is scoped under .md-blocks; without it the banner
    // would be unstyled in the studio.
    expect(container.querySelector('.md-blocks')).not.toBeNull();
  });

  it('a callout with no tone falls back to info', () => {
    const { container } = renderWithProviders(
      <TextCell item={card({ variant: 'callout' })} editMode={false} />,
    );
    expect(container.querySelector('.callout')!.classList.contains('info')).toBe(true);
  });
});

describe('TextCell — inline editing', () => {
  it('edits in place with a live preview and commits on Salvar', async () => {
    const onChange = vi.fn();
    const user = userEvent.setup();
    renderWithProviders(<TextCell item={card()} editMode onChange={onChange} />);

    await user.click(screen.getByLabelText('Editar texto'));

    const textarea = screen.getByLabelText('Conteúdo em markdown');
    await user.clear(textarea);
    await user.type(textarea, '# Novo');

    // Live preview reflects the draft BEFORE it is committed…
    const preview = screen.getByLabelText('Prévia');
    expect(within(preview).getByRole('heading', { level: 1, name: 'Novo' })).toBeInTheDocument();
    expect(onChange).not.toHaveBeenCalled();

    await user.click(screen.getByRole('button', { name: /Salvar/ }));
    expect(onChange).toHaveBeenCalledWith('n1', { text: '# Novo' });
  });

  it('Escape cancels without touching the card', async () => {
    const onChange = vi.fn();
    const user = userEvent.setup();
    renderWithProviders(<TextCell item={card()} editMode onChange={onChange} />);

    await user.click(screen.getByLabelText('Editar texto'));
    await user.type(screen.getByLabelText('Conteúdo em markdown'), 'lixo');
    await user.keyboard('{Escape}');

    expect(onChange).not.toHaveBeenCalled();
    expect(screen.queryByLabelText('Conteúdo em markdown')).not.toBeInTheDocument();
    expect(screen.getByTestId('text-card-body')).toBeInTheDocument();
  });

  it('an unchanged commit is not a change (no spurious dirty state)', async () => {
    const onChange = vi.fn();
    const user = userEvent.setup();
    renderWithProviders(<TextCell item={card()} editMode onChange={onChange} />);

    await user.click(screen.getByLabelText('Editar texto'));
    await user.click(screen.getByRole('button', { name: /Salvar/ }));
    expect(onChange).not.toHaveBeenCalled();
  });

  it('switches variant from the editor, and shows no tone select off a callout', async () => {
    const onChange = vi.fn();
    const user = userEvent.setup();
    renderWithProviders(<TextCell item={card()} editMode onChange={onChange} />);

    await user.click(screen.getByLabelText('Editar texto'));
    expect(screen.queryByLabelText('Tom do aviso')).not.toBeInTheDocument();

    await user.click(screen.getByLabelText('Tipo do cartão'));
    await user.click(screen.getByRole('option', { name: 'Aviso' }));
    expect(onChange).toHaveBeenCalledWith('n1', { variant: 'callout' });
  });

  it('picks a callout tone from the editor', async () => {
    const onChange = vi.fn();
    const user = userEvent.setup();
    renderWithProviders(
      <TextCell item={card({ variant: 'callout' })} editMode onChange={onChange} />,
    );

    await user.click(screen.getByLabelText('Editar texto'));
    await user.click(screen.getByLabelText('Tom do aviso'));
    await user.click(screen.getByRole('option', { name: 'Crítico' }));
    expect(onChange).toHaveBeenCalledWith('n1', { tone: 'neg' });
  });

  it('removes through the ✕', async () => {
    const onRemove = vi.fn();
    const user = userEvent.setup();
    renderWithProviders(<TextCell item={card()} editMode onRemove={onRemove} />);

    await user.click(screen.getByLabelText('Remover texto'));
    expect(onRemove).toHaveBeenCalledWith('n1');
  });
});

describe('TextCell — a card with quotes', () => {
  const quotes = card({ variant: 'live', title: 'Hoje', text: '', live: { quotes: ['usd'] } });

  it('is asked for by its id where only the ones of the dashboard may be read', async () => {
    const loadLive = vi.fn().mockResolvedValue({
      block: { type: 'kpis', items: [{ label: 'Dólar', value: '5,20' }] },
      source: { name: 'Banco Central', url: 'https://example.com', license: 'ODbL' },
      checkedAt: null,
    });
    renderWithProviders(<TextCell item={quotes} editMode={false} loadLive={loadLive} />);
    expect(await screen.findByText('Banco Central')).toBeInTheDocument();
    expect(loadLive).toHaveBeenCalledWith('n1', 'pt-BR');
  });

  it('is not changed in the page of another system, only taken out', () => {
    const load = () => new Promise<never>(() => {});
    const { unmount } = renderWithProviders(
      <TextCell item={quotes} editMode loadLive={load} isInside />,
    );
    expect(screen.queryByLabelText('Editar texto')).not.toBeInTheDocument();
    expect(screen.getByLabelText(i18n.t('dash:text.remove'))).toBeInTheDocument();
    unmount();
    renderWithProviders(<TextCell item={quotes} editMode loadLive={load} />);
    expect(screen.getByLabelText('Editar texto')).toBeInTheDocument();
  });
});
