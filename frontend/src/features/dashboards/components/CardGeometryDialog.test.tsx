import { act, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeAll, beforeEach, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { useEditorStore } from '../editor-store';
import type { TextItem } from '../types';
import { CardGeometryDialog } from './CardGeometryDialog';

const item: TextItem = {
  kind: 'text',
  id: 'note',
  text: 'Original content',
  variant: 'text',
  x: 0,
  y: 0,
  w: 6,
  h: 2,
};
const other: TextItem = { ...item, id: 'other', x: 6, h: 4 };
beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});
beforeEach(() => {
  useEditorStore.getState().enterEdit('dashboard', [item, other]);
});

it('reviews dimensions locally, applies by keyboard, and preserves text and other cards', async () => {
  const user = userEvent.setup();
  const close = vi.fn();
  render(<CardGeometryDialog item={item} onClose={close} />);
  await user.click(screen.getByRole('button', { name: 'Largura inteira' }));
  expect(screen.getByRole('status')).toHaveTextContent('sobrepõe outro card');
  expect(useEditorStore.getState().dirty).toBe(false);
  await user.click(screen.getByRole('button', { name: 'Colocar no final' }));
  expect(screen.getByLabelText('Linha inicial')).toHaveValue(5);
  const height = screen.getByLabelText('Altura em linhas');
  await user.clear(height);
  await user.type(height, '3');
  screen.getByRole('button', { name: 'Aplicar ao rascunho' }).focus();
  await user.keyboard('{Enter}');
  expect(close).toHaveBeenCalledOnce();
  expect(useEditorStore.getState().draftLayout).toEqual([
    { ...item, x: 0, y: 4, w: 12, h: 3 },
    other,
  ]);
});

it('shows focused validation and retries without discarding form values', async () => {
  const user = userEvent.setup();
  const close = vi.fn();
  render(<CardGeometryDialog item={item} onClose={close} />);
  await user.click(screen.getByRole('button', { name: 'Largura inteira' }));
  await user.click(screen.getByRole('button', { name: 'Aplicar ao rascunho' }));
  expect(screen.getByRole('alert')).toHaveFocus();
  expect(screen.getByLabelText('Largura em colunas')).toHaveValue(12);
  expect(close).not.toHaveBeenCalled();
  expect(useEditorStore.getState().dirty).toBe(false);
  await user.clear(screen.getByLabelText('Altura em linhas'));
  await user.type(screen.getByLabelText('Altura em linhas'), '41');
  await user.click(screen.getByRole('button', { name: 'Aplicar ao rascunho' }));
  expect(screen.getByRole('alert')).toHaveTextContent('números inteiros');
});

it('cancels without changing the draft and refuses a late external position change', async () => {
  const user = userEvent.setup();
  const close = vi.fn();
  const first = render(<CardGeometryDialog item={item} onClose={close} />);
  await user.click(screen.getByRole('button', { name: 'Mover para baixo' }));
  await user.click(screen.getByRole('button', { name: 'Cancelar' }));
  expect(useEditorStore.getState().draftLayout).toEqual([item, other]);
  expect(close).toHaveBeenCalledOnce();
  first.unmount();
  render(<CardGeometryDialog item={item} onClose={close} />);
  const state = useEditorStore.getState();
  act(() =>
    state.updateItemGeometry('text:note', { ...item, y: 8 }, { item, session: state.editSession }),
  );
  await user.click(screen.getByRole('button', { name: 'Aplicar ao rascunho' }));
  expect(screen.getByRole('alert')).toHaveTextContent('sessão de edição mudou');
  expect(useEditorStore.getState().draftLayout?.[0].y).toBe(8);
});
