import { act, render, screen } from '@testing-library/react';
import { createMemoryRouter, RouterProvider, useLocation } from 'react-router';
import { afterEach, expect, it } from 'vitest';
import { RequireAuth } from '../RequireAuth';
import { useSessionStore } from '../session-store';

const first = { ulid: 'first', name: 'First', email: 'first@example.test' };
function LoginProbe() {
  const { state } = useLocation();
  return <p>Return to: {state?.from ?? 'default home'}</p>;
}
function mount() {
  const router = createMemoryRouter(
    [
      {
        element: <RequireAuth />,
        children: [
          { path: '/private', element: <input aria-label="Private draft" defaultValue="" /> },
        ],
      },
      { path: '/login', element: <LoginProbe /> },
    ],
    { initialEntries: ['/private?q=customer-secret'] },
  );
  render(<RouterProvider router={router} />);
  return router;
}
afterEach(() => {
  act(() => useSessionStore.getState().clearSession());
});

it('keeps an explicitly opened anonymous deep link as the return destination', async () => {
  useSessionStore.getState().clearSession();
  mount();
  expect(await screen.findByText('Return to: /private?q=customer-secret')).toBeInTheDocument();
});

it('does not carry an ended session’s private URL into the next login', async () => {
  useSessionStore.getState().setSession(first, 'first-token');
  mount();
  await screen.findByRole('textbox', { name: 'Private draft' });
  act(() => useSessionStore.getState().clearSession());
  expect(await screen.findByText('Return to: default home')).toBeInTheDocument();
});

it('remounts component-local draft state when the person changes without navigation', async () => {
  useSessionStore.getState().setSession(first, 'first-token');
  mount();
  const input = await screen.findByRole('textbox', { name: 'Private draft' });
  (input as HTMLInputElement).value = 'First private text';
  act(() => useSessionStore.getState().setSession({ ...first, ulid: 'second' }, 'second-token'));
  expect(screen.getByRole('textbox', { name: 'Private draft' })).not.toBe(input);
  expect(screen.getByRole('textbox', { name: 'Private draft' })).toHaveValue('');
});
