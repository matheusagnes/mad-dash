/** The maps that the organization made, from GeoJSON files. */
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '@/lib/http';
import { widgetKeys } from './queries';

export interface RegionMap {
  ulid: string;
  name: string;
  places: number;
}

const BASE = '/api/v1/regions';
export const regionKeys = ['regions'];

export const useRegions = () =>
  useQuery({ queryKey: regionKeys, queryFn: () => api.get<RegionMap[]>(BASE) });

function useWrite<T, R>(write: (value: T) => Promise<R>) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: write,
    onSuccess: () => {
      void client.invalidateQueries({ queryKey: widgetKeys.all });
      return client.invalidateQueries({ queryKey: regionKeys });
    },
  });
}

export const useCreateRegion = () =>
  useWrite((region: { name: string; property: string; file: string }) =>
    api.post<RegionMap>(BASE, region),
  );

export const useRenameRegion = () =>
  useWrite(({ ulid, name }: { ulid: string; name: string }) =>
    api.patch<RegionMap>(`${BASE}/${ulid}`, { name }),
  );

export const useDeleteRegion = () =>
  useWrite((ulid: string) => api.delete<null>(`${BASE}/${ulid}`));

/** What a file has to choose from: the properties of its places that may be a name. */
export function propertiesOf(content: string): Array<{ name: string; example: string }> | null {
  let file: unknown;
  try {
    file = JSON.parse(content);
  } catch {
    return null;
  }
  const features = (file as { type?: unknown; features?: unknown } | null)?.features;
  if ((file as { type?: unknown } | null)?.type !== 'FeatureCollection' || !Array.isArray(features))
    return null;
  const found = new Map<string, { filled: number; values: Set<string> }>();
  for (const feature of features as Array<{ properties?: Record<string, unknown> | null }>) {
    for (const [name, value] of Object.entries(feature?.properties ?? {})) {
      if ((typeof value !== 'string' && typeof value !== 'number') || String(value).trim() === '')
        continue;
      const seen = found.get(name) ?? { filled: 0, values: new Set<string>() };
      seen.filled += 1;
      seen.values.add(String(value));
      found.set(name, seen);
    }
  }
  const isNumber = (value: string) => value !== '' && !Number.isNaN(Number(value));
  return (
    [...found]
      .filter(([, { filled }]) => filled === features.length)
      .map(([name, { values }]) => ({ name, example: [...values][0]!, values }))
      // A text that is different in each place is most likely its name.
      .sort(
        (a, b) =>
          Number(isNumber(a.example)) - Number(isNumber(b.example)) ||
          b.values.size - a.values.size,
      )
      .map(({ name, example }) => ({ name, example }))
  );
}
