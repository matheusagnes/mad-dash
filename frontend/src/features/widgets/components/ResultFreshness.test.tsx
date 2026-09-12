import { render, screen } from '@testing-library/react';
import { beforeAll, describe, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { ResultFreshness } from './ResultFreshness';

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});
describe('result freshness', () => {
  it('distinguishes calculation time, stored-copy time and a cache hit', () => {
    render(
      <ResultFreshness
        meta={{
          generatedAt: '2026-09-08T10:00:00Z',
          materializedAt: '2026-09-07T10:00:00Z',
          cache: 'hit',
        }}
      />,
    );
    expect(screen.getByText(/^Resultado calculado em/)).toBeVisible();
    expect(screen.getByText(/^Cópia dos dados de/)).toBeVisible();
    expect(screen.getByText('Resultado em cache')).toBeVisible();
    expect(screen.queryByText(/Publicado|Salvo/)).not.toBeInTheDocument();
  });
  it('does not invent a timestamp when the server sends none or an invalid date', () => {
    const { container } = render(<ResultFreshness meta={{ generatedAt: 'invalid' }} />);
    expect(container).toBeEmptyDOMElement();
  });
});
