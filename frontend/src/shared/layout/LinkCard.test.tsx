import { fireEvent, render, screen } from '@testing-library/react';
import { createInstance } from 'i18next';
import { initReactI18next } from 'react-i18next';
import { expect, it, vi } from 'vitest';
import { addFilterTexts } from '../filters/texts';
import { LinkCard } from './LinkCard';

const i18n = createInstance();
void i18n.use(initReactI18next).init({ lng: 'pt-BR', resources: {} });
addFilterTexts(i18n);

it('opens an address outside in another tab, which knows nothing of this one', () => {
  render(<LinkCard item={{ title: 'Ajuda', text: 'Como ler', url: 'https://example.com/a' }} />);
  const link = screen.getByRole('link', { name: /Ajuda/ });
  expect(link).toHaveAttribute('href', 'https://example.com/a');
  expect(link).toHaveAttribute('rel', 'noopener noreferrer');
});

it.each([
  { title: 'Folha', text: '', closed: true },
  { title: 'Folha', text: '', url: 'javascript:alert(1)' },
  { title: 'Folha', text: '' },
])('does not open %o', (item) => {
  render(<LinkCard item={item} />);
  expect(screen.queryByRole('link')).toBeNull();
  expect(screen.queryByText('Folha')).toBeNull();
});

it('goes to another dashboard without loading the page again', () => {
  const open = vi.fn();
  render(
    <LinkCard item={{ title: 'Vendas', text: '' }} inside={{ href: '/dashboards/x', open }} />,
  );
  const link = screen.getByRole('link', { name: 'Vendas' });
  fireEvent.click(link, { ctrlKey: true });
  expect(open).not.toHaveBeenCalled();
  fireEvent.click(link);
  expect(open).toHaveBeenCalledOnce();
});
