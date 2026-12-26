import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { ApiError, api } from '@/lib/http';
import { addressHere, forgetHere, rememberDevice, thisDevice, type Address } from './browser';

export interface Device {
  id: number;
  /** "Chrome, Android", or empty when the browser did not say. */
  name: string;
  createdAt: string;
  lastSentAt: string | null;
  failed: boolean;
}

interface Devices {
  /** What the browser asks for before it lets the installation write to it. */
  key: string;
  devices: Device[];
}

const BASE = '/api/v1/me/devices';
const devicesKey = ['account', 'devices'] as const;

export function useDevices() {
  return useQuery({ queryKey: devicesKey, queryFn: () => api.get<Devices>(BASE) });
}

export class NoticesBlocked extends Error {}

export function useAddDevice() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: async (key: string) => {
      if ((await Notification.requestPermission()) !== 'granted') throw new NoticesBlocked();
      const device = await api.post<Device>(BASE, await addressHere(key));
      rememberDevice(device.id);
    },
    onSettled: () => client.invalidateQueries({ queryKey: devicesKey }),
  });
}

export function useTestDevice() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (id: number) => api.post<null>(`${BASE}/${id}/test`),
    onSettled: () => client.invalidateQueries({ queryKey: devicesKey }),
  });
}

export function useRemoveDevice() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: async (id: number) => {
      await api.delete<null>(`${BASE}/${id}`);
      if (id === thisDevice()) await forgetHere();
    },
    onSettled: () => client.invalidateQueries({ queryKey: devicesKey }),
  });
}

/**
 * Ties the notices of this browser to the session that is open in it now. When the server does not
 * know the device for this person, it was removed or is of whoever was here before: it ends here too.
 */
export async function renewDevice(): Promise<void> {
  const id = thisDevice();
  if (id === null) return;
  try {
    if (Notification.permission !== 'granted') throw new NoticesBlocked();
    const { key } = await api.get<Devices>(BASE);
    const address: Address = await addressHere(key);
    await api.put<Device>(`${BASE}/${id}`, address);
  } catch (error) {
    if (error instanceof NoticesBlocked || (error instanceof ApiError && error.status === 404)) {
      await forgetHere();
    }
  }
}
