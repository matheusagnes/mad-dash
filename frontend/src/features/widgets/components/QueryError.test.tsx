import { render, screen } from '@testing-library/react';
import { beforeAll, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { ApiError } from '@/lib/http';
import { QueryError } from './QueryError';

beforeAll(() => i18n.changeLanguage('pt-BR'));

const failed = (details: Record<string, unknown>) =>
  new ApiError(422, 'query.failed', 'The query failed to execute.', details);

it('says the reason in our words, and what the database said to who may read it', () => {
  const said = 'no such column: totl <img src=x onerror=alert(1)>';
  const { container } = render(
    <QueryError error={failed({ hint: 'unknown_column', driverMessage: said })} />,
  );
  expect(screen.getByRole('alert')).toHaveTextContent('O banco de dados recusou a consulta.');
  expect(screen.getByRole('alert')).toHaveTextContent('Uma coluna da consulta não existe');
  expect(screen.getByText(said)).toBeInTheDocument();
  expect(container.querySelector('img')).toBeNull();
});

it('leaves out a reason that has no words', () => {
  render(<QueryError error={failed({ hint: 'something_new' })} />);
  expect(screen.getByRole('alert')).toHaveTextContent(/^O banco de dados recusou a consulta\.$/);
});
