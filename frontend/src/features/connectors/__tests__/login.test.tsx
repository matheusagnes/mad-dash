import { afterEach, expect, it, vi } from 'vitest';
import { cameBack, goTo } from '../login';

afterEach(() => {
  vi.unstubAllGlobals();
  sessionStorage.clear();
});

it('remembers the state for a service that does not give it back, and only once', () => {
  const assign = vi.fn();
  vi.stubGlobal('location', { assign });
  goTo('https://accounts.crm.example/authorize?client_id=1&state=st4te');
  expect(assign).toHaveBeenCalledOnce();
  expect(cameBack('?code=c0de')).toEqual({ state: 'st4te', code: 'c0de' });
  expect(cameBack('?code=c0de')).toEqual({ state: '', code: 'c0de' });
});

it('believes the state of the address before its own', () => {
  sessionStorage.setItem('md.connector.state', 'mine');
  expect(cameBack('?code=c&state=theirs').state).toBe('theirs');
});
