import { useEffect } from 'react';
import { useNavigate } from 'react-router';
import { useSessionStore } from '@/features/auth/session-store';
import { renewDevice } from './api';
import { noticesWork } from './browser';

/** Goes to the page of a notice that somebody touched, and keeps the device of this session. */
export function useNotices(): void {
  const navigate = useNavigate();
  const token = useSessionStore((state) => state.token);

  useEffect(() => {
    if (token !== null && noticesWork()) void renewDevice();
  }, [token]);

  useEffect(() => {
    if (!noticesWork()) return;
    const go = ({ data }: MessageEvent<{ kind?: string; page?: string } | null>) => {
      if (data?.kind === 'notice' && data.page?.startsWith('/')) void navigate(data.page);
    };
    navigator.serviceWorker.addEventListener('message', go);
    // They wait for whoever listens only after the page loads.
    navigator.serviceWorker.startMessages();
    return () => navigator.serviceWorker.removeEventListener('message', go);
  }, [navigate]);
}
