import { StrictMode, useState } from 'react';
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { useForm } from 'react-hook-form';
import { expect, it } from 'vitest';
import {
  Form,
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from './form';
import { Input } from './input';

function Example({ extra = false }: { extra?: boolean }) {
  const form = useForm({ defaultValues: { name: '' } });
  const [description, setDescription] = useState(false);
  const [customId, setCustomId] = useState('first-help');
  return (
    <Form {...form}>
      <form onSubmit={form.handleSubmit(() => undefined)} noValidate>
        <FormField
          control={form.control}
          name="name"
          rules={{ required: 'Enter a name' }}
          render={({ field }) => (
            <FormItem>
              <FormLabel>Name</FormLabel>
              <FormControl aria-describedby={extra ? 'external-help' : undefined}>
                <Input {...field} />
              </FormControl>
              {description && <FormDescription id={customId}>Use your full name</FormDescription>}
              <FormMessage />
            </FormItem>
          )}
        />
        {extra && <p id="external-help">Visible to your team</p>}
        <button type="submit">Save</button>
        <button type="button" onClick={() => setDescription((value) => !value)}>
          Toggle instructions
        </button>
        <button type="button" onClick={() => setCustomId('updated-help')}>
          Rename instructions
        </button>
      </form>
    </Form>
  );
}

it('describes only mounted content, following optional instructions and custom IDs', async () => {
  const user = userEvent.setup();
  render(
    <StrictMode>
      <Example />
    </StrictMode>,
  );
  const input = screen.getByRole('textbox', { name: 'Name' });
  expect(input).not.toHaveAttribute('aria-describedby');
  await user.click(screen.getByRole('button', { name: 'Toggle instructions' }));
  expect(input).toHaveAccessibleDescription('Use your full name');
  expect(input).toHaveAttribute('aria-describedby', 'first-help');
  await user.click(screen.getByRole('button', { name: 'Rename instructions' }));
  expect(input).toHaveAttribute('aria-describedby', 'updated-help');
  await user.click(screen.getByRole('button', { name: 'Toggle instructions' }));
  expect(input).not.toHaveAttribute('aria-describedby');
});

it('associates a focused validation error without a description and removes the reference on recovery', async () => {
  const user = userEvent.setup();
  render(<Example />);
  const input = screen.getByRole('textbox', { name: 'Name' });
  await user.click(screen.getByRole('button', { name: 'Save' }));
  expect(input).toHaveFocus();
  expect(input).toHaveAttribute('aria-invalid', 'true');
  expect(input).toHaveAccessibleDescription('Enter a name');
  expect(screen.getByRole('alert')).toHaveTextContent('Enter a name');
  await user.type(input, 'Ana');
  expect(input).toHaveAttribute('aria-invalid', 'false');
  expect(input).not.toHaveAttribute('aria-describedby');
  expect(screen.queryByRole('alert')).toBeNull();
});

it('preserves external help together with instructions and errors', async () => {
  const user = userEvent.setup();
  render(<Example extra />);
  const input = screen.getByRole('textbox', { name: 'Name' });
  await user.click(screen.getByRole('button', { name: 'Toggle instructions' }));
  await user.click(screen.getByRole('button', { name: 'Save' }));
  expect(input).toHaveAccessibleDescription('Visible to your team Use your full name Enter a name');
  await user.click(screen.getByRole('button', { name: 'Toggle instructions' }));
  expect(input).toHaveAccessibleDescription('Visible to your team Enter a name');
  await user.type(input, 'Ana');
  expect(input).toHaveAccessibleDescription('Visible to your team');
});
