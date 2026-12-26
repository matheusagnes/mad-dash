import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter, Route, Routes } from 'react-router';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { ApiError } from '@/lib/http';
import { studiesApi, type Study } from '../api';
import { PresentDialog } from '../PresentDialog';
import { StudiesPage } from '../StudiesPage';
import { StudyPage } from '../StudyPage';

vi.mock('@/features/downloads/api', () => ({ useMayDownload: () => true }));
vi.mock('@/shared/blocks/BlockRenderer', () => ({ BlockRenderer: () => <div>a chart</div> }));

const attack = '<img src=x onerror=alert(1)>';

const page = (title: string) => ({
  title,
  text: `South sold R$ 30. ${attack}`,
  score: 8,
  why: 'It has the parts.',
  block: { type: 'kpis', items: [] } as never,
  source: { dataset: 'm1', name: 'Sales', verified: true },
  generatedAt: '2026-12-26T10:00:00+00:00',
  rows: 2,
});

const study = (change: Partial<Study> = {}): Study => ({
  ulid: 's1',
  kind: 'research',
  title: 'Where the money comes from',
  question: 'Where from?',
  dashboard: null,
  status: 'ready',
  cut: null,
  error: null,
  stopping: false,
  pages: 0,
  createdAt: '2026-12-26T10:00:00+00:00',
  plan: ['Which region?', 'Which month?'],
  found: [],
  report: [],
  queries: 3,
  calls: 2,
  tokens: 100,
  limits: { queries: 40, tokens: 1000, seconds: 600 },
  ...change,
});

function open(path: string) {
  return render(
    <QueryClientProvider
      client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}
    >
      <MemoryRouter initialEntries={[path]}>
        <Routes>
          <Route path="/studies" element={<StudiesPage />} />
          <Route path="/studies/:ulid" element={<StudyPage />} />
          <Route
            path="/board"
            element={
              <PresentDialog dashboard="d1" filters={{ place: 'north' }} onClose={() => {}} />
            }
          />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

beforeEach(async () => {
  vi.restoreAllMocks();
  await i18n.changeLanguage('pt-BR');
});

describe('studies', () => {
  it('asks a question and opens its plan, to change before it starts', async () => {
    const user = userEvent.setup();
    vi.spyOn(studiesApi, 'list').mockResolvedValue([]);
    const planned = study({ status: 'planned' });
    const create = vi.spyOn(studiesApi, 'create').mockResolvedValue(planned);
    vi.spyOn(studiesApi, 'find').mockResolvedValue(planned);
    const start = vi
      .spyOn(studiesApi, 'start')
      .mockResolvedValue(study({ status: 'running', plan: [] }));
    open('/studies');

    await user.type(await screen.findByLabelText('O que você quer descobrir?'), ' Where from? ');
    await user.click(screen.getByRole('button', { name: 'Montar o plano' }));
    expect(create).toHaveBeenCalledWith({ question: 'Where from?', locale: 'pt-BR' });

    await user.click(await screen.findByRole('button', { name: 'Descer a pergunta 1' }));
    await user.click(screen.getByRole('button', { name: 'Acrescentar pergunta' }));
    await user.type(screen.getByLabelText('Pergunta 3'), 'Which store?');
    await user.click(screen.getByRole('button', { name: 'Tirar a pergunta 1' }));
    await user.click(screen.getByRole('button', { name: 'Começar a pesquisa' }));
    expect(start).toHaveBeenCalledWith('s1', ['Which region?', 'Which store?']);
    expect(await screen.findByText('3 de 40 consultas, 0 achado')).toBeInTheDocument();
  });

  it('shows what was found as text, and hides nothing without saying so', async () => {
    const user = userEvent.setup();
    vi.spyOn(studiesApi, 'find').mockResolvedValue(
      study({
        cut: 'queries',
        found: [page('South leads'), null, page('March was the best')],
        report: [{ text: `Mostly the south. ${attack}`, pages: [1] }],
      }),
    );
    const { container } = open('/studies/s1');

    expect(await screen.findByText(/O limite de consultas acabou/)).toBeInTheDocument();
    expect(screen.getByText(/Uma parte não aparece/)).toBeInTheDocument();
    expect(container.querySelector('img')).toBeNull();
    expect(screen.getByRole('link', { name: 'Ir para o gráfico 1' })).toHaveAttribute(
      'href',
      '#finding-1',
    );
    expect(screen.getAllByRole('link', { name: 'Sales' })[0]).toHaveAttribute('href', '/models/m1');

    await user.click(screen.getByRole('button', { name: 'Apresentar' }));
    const slides = screen.getByRole('dialog');
    expect(within(slides).getByRole('heading', { name: 'South leads' })).toBeInTheDocument();
    await user.keyboard('{ArrowRight}');
    expect(within(slides).getByRole('heading', { name: 'March was the best' })).toBeInTheDocument();
    expect(within(slides).getByRole('button', { name: 'Próximo' })).toBeDisabled();
    await user.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  });

  it('stops one that is being made', async () => {
    const user = userEvent.setup();
    vi.spyOn(studiesApi, 'find').mockResolvedValue(study({ status: 'running' }));
    const stop = vi
      .spyOn(studiesApi, 'stop')
      .mockResolvedValue(study({ status: 'running', stopping: true }));
    open('/studies/s1');
    await user.click(await screen.findByRole('button', { name: 'Parar' }));
    expect(stop).toHaveBeenCalledWith('s1');
    expect(await screen.findByText('Parando…')).toBeInTheDocument();
  });

  it('says why there is nothing', async () => {
    vi.spyOn(studiesApi, 'find').mockResolvedValue(study({ status: 'failed', error: 'no_credit' }));
    open('/studies/s1');
    expect(await screen.findByRole('alert')).toHaveTextContent('A conta de IA está sem crédito.');
  });

  it('asks for a presentation with the filters of the dashboard', async () => {
    const user = userEvent.setup();
    const create = vi
      .spyOn(studiesApi, 'create')
      .mockRejectedValueOnce(new ApiError(429, 'ai.study_too_many', 'Wait.'))
      .mockResolvedValue(study({ status: 'running', kind: 'presentation' }));
    vi.spyOn(studiesApi, 'find').mockResolvedValue(
      study({ status: 'running', kind: 'presentation' }),
    );
    open('/board');
    await user.click(screen.getByRole('button', { name: 'Criar' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('Você já tem duas em andamento.');
    await user.click(screen.getByRole('button', { name: 'Criar' }));
    expect(create).toHaveBeenLastCalledWith({
      dashboard: 'd1',
      filters: { place: 'north' },
      locale: 'pt-BR',
    });
    expect(await screen.findByText(/Criando a apresentação/)).toBeInTheDocument();
  });
});
