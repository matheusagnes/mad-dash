import { useEffect, useMemo, useState } from 'react';
import { drawingOf, type OutlineFile, STATES } from './brazil-map';
import { getBlockLocale } from './format';

const kept = new Map<string, Promise<OutlineFile>>();

/** The outlines of a region are only loaded by who sees a map of them, and once. */
function load(region: string): Promise<OutlineFile> {
  const known = kept.get(region);
  if (known) return known;
  const base = (import.meta.env.VITE_API_URL ?? '').replace(/\/+$/, '');
  const loading = fetch(`${base}/api/public/v1/places/${encodeURIComponent(region)}`).then(
    (answer) => {
      if (!answer.ok) throw new Error(`The map answered ${answer.status}.`);
      return answer.json() as Promise<OutlineFile>;
    },
  );
  kept.set(region, loading);
  loading.catch(() => kept.delete(region));
  return loading;
}

/** `own` is the drawing of a map of the organization, which comes with the answer. */
export function useOutlines(region: string | undefined, own?: OutlineFile) {
  const [got, setGot] = useState<{ region: string; file: OutlineFile | null } | null>(null);
  const [tries, setTries] = useState(0);
  const asked = own ? undefined : region;
  useEffect(() => {
    if (!asked) return;
    let isHere = true;
    load(asked).then(
      (file) => isHere && setGot({ region: asked, file }),
      () => isHere && setGot({ region: asked, file: null }),
    );
    return () => {
      isHere = false;
    };
  }, [asked, tries]);

  const isCurrent = got !== null && got.region === asked;
  const file = own ?? (isCurrent ? got.file : null);
  const locale = getBlockLocale();
  // eslint-disable-next-line react-hooks/exhaustive-deps -- the names are in the language of the reader
  const drawing = useMemo(() => (file ? drawingOf(file) : null), [file, locale]);
  return {
    drawing: region ? drawing : STATES,
    hasFailed: isCurrent && got.file === null,
    retry: () => {
      setGot(null);
      setTries((n) => n + 1);
    },
  };
}
