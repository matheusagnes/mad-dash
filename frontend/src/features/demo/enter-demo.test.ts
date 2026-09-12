import { beforeEach, expect, it, vi } from 'vitest';
import { useSessionStore } from '@/features/auth/session-store';
import { enterDemo } from './enter-demo';

const demo = { expiresAt: '2099-01-01T00:00:00Z', dashboardUlid: 'fresh-dashboard' };
const session = {
  user: { ulid: 'new-visitor', name: 'Visitor', email: 'visitor@demo.invalid', demo },
  token: 'new-token',
  demo,
};

beforeEach(() => useSessionStore.getState().clearSession());

it('does not mount the old editor with the replacement token while routing is pending', async () => {
  let finish!: () => void;
  const navigate = vi.fn(
    () =>
      new Promise<void>((resolve) => {
        finish = resolve;
      }),
  );
  const transition = enterDemo(session, navigate);
  expect(navigate).toHaveBeenCalledWith('/dashboards/fresh-dashboard', { replace: true });
  expect(useSessionStore.getState().phase).toBe('resolving');
  expect(useSessionStore.getState().token).toBe('new-token');
  finish();
  await transition;
  expect(useSessionStore.getState().phase).toBe('authed');
});

it('does not restore a superseded session when a delayed route finishes', async () => {
  let finish!: () => void;
  const transition = enterDemo(
    session,
    () =>
      new Promise<void>((resolve) => {
        finish = resolve;
      }),
  );
  useSessionStore.getState().clearSession();
  finish();
  await transition;
  expect(useSessionStore.getState().phase).toBe('unauthed');
  expect(useSessionStore.getState().user).toBeNull();
});
