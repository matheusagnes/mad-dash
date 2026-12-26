import { render, screen } from '@testing-library/react';
import { beforeAll, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { OpensNotice } from './OpensNotice';

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

it('counts the people of customers apart, and names only the ones it was told', () => {
  render(
    <OpensNotice
      opens={{
        people: 0,
        customers: [{ name: 'KILO', people: 1 }, { people: 3 }],
        shared: [{ dataSource: { name: 'Vendas' }, customer: { name: 'KILO' } }],
      }}
    />,
  );
  const said = screen.getByRole('alert');
  expect(said).toHaveTextContent('1 pessoa do cliente KILO');
  expect(said).toHaveTextContent('3 pessoas de clientes');
  expect(said).toHaveTextContent('todas as linhas de Vendas');
  expect(said).not.toHaveTextContent('0 pessoas');
});
