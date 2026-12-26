import { useEffect, useState } from 'react';
import { type Drawing, drawingOf, type OutlineFile, STATES } from './brazil-map';

const kept = new Map<string, Promise<Drawing>>();

/** The municipalities of a state are only loaded by who sees a map of them, and once. */
function load(region: string): Promise<Drawing> {
  const known = kept.get(region);
  if (known) return known;
  const base = (import.meta.env.VITE_API_URL ?? '').replace(/\/+$/, '');
  const loading = fetch(`${base}/api/public/v1/places/${encodeURIComponent(region)}`)
    .then((answer) => {
      if (!answer.ok) throw new Error(`The map answered ${answer.status}.`);
      return answer.json() as Promise<OutlineFile>;
    })
    .then(drawingOf);
  kept.set(region, loading);
  loading.catch(() => kept.delete(region));
  return loading;
}

export function useOutlines(region: string | undefined) {
  const [got, setGot] = useState<{ region: string; drawing: Drawing | null } | null>(null);
  const [tries, setTries] = useState(0);
  useEffect(() => {
    if (!region) return;
    let isHere = true;
    load(region).then(
      (drawing) => isHere && setGot({ region, drawing }),
      () => isHere && setGot({ region, drawing: null }),
    );
    return () => {
      isHere = false;
    };
  }, [region, tries]);

  const isCurrent = got !== null && got.region === region;
  return {
    drawing: region ? (isCurrent ? got.drawing : null) : STATES,
    hasFailed: isCurrent && got.drawing === null,
    retry: () => {
      setGot(null);
      setTries((n) => n + 1);
    },
  };
}
