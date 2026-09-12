import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeAll, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { useBuilderStore } from '../../builder-store';
import { ReaderNotesFields } from './ReaderNotesFields';

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});
it('keeps reader text in the saved display draft and supports undo', async () => {
  const store = useBuilderStore;
  store.getState().init({ kind: 'sql', dataSourceUlid: 'source' });
  render(<ReaderNotesFields />);
  const user = userEvent.setup();
  await user.click(screen.getByText('Explique esta análise'));
  await user.type(screen.getByLabelText('Definição'), 'Pedidos pagos');
  await user.type(screen.getByLabelText('Origem descrita pelo autor'), 'ERP');
  await user.tab();
  expect(store.getState().draft.display.style.readerNotes).toEqual({
    definition: 'Pedidos pagos',
    source: 'ERP',
  });
  store.getState().undo();
  expect(store.getState().draft.display.style.readerNotes).toEqual({ definition: 'Pedidos pagos' });
});
