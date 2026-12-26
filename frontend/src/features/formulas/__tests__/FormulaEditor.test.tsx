import { useState } from 'react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { FormulaEditor } from '../FormulaEditor';
import { formulasApi, type FormulaKind, type FormulaName } from '../api';

const role = vi.hoisted(() => ({ current: 'editor' }));
vi.mock('@/features/organizations/queries', () => ({
  useCurrentRole: () => ({ role: role.current }),
}));

const names: FormulaName[] = [{ name: 'total', label: 'Total bruto', type: 'number' }];

function Editor({ kind = 'field' }: { kind?: FormulaKind }) {
  const [value, setValue] = useState('');
  return (
    <FormulaEditor label="Fórmula" kind={kind} names={names} value={value} onChange={setValue} />
  );
}
const show = (kind?: FormulaKind) => {
  const outside = vi.fn();
  render(
    <QueryClientProvider client={new QueryClient()}>
      <div onKeyDown={(event) => event.key === 'Escape' && outside()}>
        <Editor kind={kind} />
      </div>
    </QueryClientProvider>,
  );
  return { outside, input: screen.getByRole<HTMLTextAreaElement>('textbox', { name: 'Fórmula' }) };
};

beforeEach(async () => {
  await i18n.changeLanguage('pt-BR');
  role.current = 'editor';
  vi.restoreAllMocks();
  vi.spyOn(formulasApi, 'functions').mockResolvedValue([
    {
      name: 'round',
      group: 'number',
      arguments: ['number', 'decimals?'],
      in: ['field', 'summary'],
    },
    { name: 'sum', group: 'summary', arguments: ['number'], in: ['summary'] },
  ]);
  vi.spyOn(formulasApi, 'check').mockImplementation(async ({ text }) => ({
    text: text.replace(/\s*\/\s*/g, ' / '),
    type: 'number',
    problem: null,
  }));
});

it('is written with the keyboard: a function, a name, and what the function takes', async () => {
  const user = userEvent.setup();
  const { input, outside } = show();
  await user.type(input, 'rou');
  const option = await screen.findByRole('option', { name: /round/ });
  expect(input).toHaveAttribute('aria-activedescendant', option.id);
  await user.keyboard('{Enter}');
  expect(input).toHaveValue('round()');
  expect(input).toHaveAccessibleDescription(/round\(número, \[casas\]\)/);

  await user.keyboard('bru');
  await user.keyboard('{Escape}');
  expect(outside).not.toHaveBeenCalled();
  expect(screen.queryByRole('listbox')).toBeNull();
  await user.keyboard('{Control>} {/Control}{Tab}/2');
  expect(input).toHaveValue('round(total/2)');

  await waitFor(() => expect(screen.getByRole('button', { name: 'Formatar' })).toBeEnabled());
  await user.click(screen.getByRole('button', { name: 'Formatar' }));
  expect(input).toHaveValue('round(total / 2)');
});

it('offers only the functions of its kind', async () => {
  const { unmount } = render(<div />);
  unmount();
  show('field');
  await userEvent.click(await screen.findByText('Campos e funções'));
  expect(screen.getByText('arredonda')).toBeInTheDocument();
  expect(screen.queryByText('soma das linhas')).toBeNull();
});

it('says what is wrong in the language of the person, and goes there', async () => {
  vi.spyOn(formulasApi, 'check').mockResolvedValue({
    text: 'total + totl',
    type: null,
    problem: {
      message: "Unknown name 'totl'.",
      details: { reason: 'name', line: 1, col: 9, token: 'totl', suggestion: 'total' },
    },
  });
  const user = userEvent.setup();
  const { input } = show();
  await user.type(input, 'total + totl');
  await waitFor(() => expect(input).toBeInvalid());
  expect(input).toHaveAccessibleDescription(/“totl” não existe aqui\. Seria “total”\?/);
  await user.click(screen.getByRole('button', { name: 'Linha 1, coluna 9:' }));
  expect([input.selectionStart, input.selectionEnd]).toEqual([8, 12]);
});

it('keeps what the assistant wrote out of the formula until somebody takes it', async () => {
  const draft = vi.spyOn(formulasApi, 'draft').mockResolvedValue({ text: 'total * 2' });
  const user = userEvent.setup();
  const { input } = show();
  await user.type(input, 'total');
  await user.keyboard('{Escape}');
  await user.click(screen.getByRole('button', { name: 'Escrever com o assistente' }));
  await user.type(screen.getByRole('textbox', { name: /Diga o que/ }), 'o dobro{Enter}');
  await screen.findByText('total * 2');
  expect(draft.mock.calls[0][0]).toEqual({ kind: 'field', names, text: 'total', ask: 'o dobro' });
  expect(input).toHaveValue('total');
  await user.click(screen.getByRole('button', { name: 'Usar esta fórmula' }));
  expect(input).toHaveValue('total * 2');
});

it('does not offer the assistant to whoever only reads', () => {
  role.current = 'viewer';
  show();
  expect(screen.queryByRole('button', { name: 'Escrever com o assistente' })).toBeNull();
});
