/**
 * For somebody of the organization: the customer whose databases the dashboard on the screen is
 * read from. It lasts while the page is open.
 */
import { useEffect } from 'react';
import { create } from 'zustand';
import { queryClient } from '@/app/query-client';

const useStore = create<{ ulid: string }>()(() => ({ ulid: '' }));

export const seenAs = (): string | null => useStore.getState().ulid || null;

function see(ulid: string): void {
  if (useStore.getState().ulid === ulid) return;
  useStore.setState({ ulid });
  // The numbers on the screen are of the other one.
  void queryClient.resetQueries({ predicate: ({ queryKey }) => queryKey[0] === 'widgets' });
}

export function useSeenAs(): [string, (ulid: string) => void] {
  const ulid = useStore((state) => state.ulid);
  useEffect(() => () => see(''), []);
  return [ulid, see];
}
