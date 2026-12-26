import { useEffect, useState } from 'react';
import { useMutation, useQuery } from '@tanstack/react-query';
import { formulasApi, type CheckedFormula, type FormulaKind, type FormulaName } from './api';

export const useFormulaFunctions = () =>
  useQuery({
    queryKey: ['formulas', 'functions'],
    queryFn: formulasApi.functions,
    staleTime: Infinity,
  });

const PAUSE_MS = 400;

/** What the server says of a formula, after whoever writes it stops for a moment. */
export function useCheckedFormula(
  kind: FormulaKind,
  names: FormulaName[],
  text: string,
): CheckedFormula | null {
  const [settled, setSettled] = useState(text);
  useEffect(() => {
    const timer = setTimeout(() => setSettled(text), PAUSE_MS);
    return () => clearTimeout(timer);
  }, [text]);
  const { data } = useQuery({
    queryKey: ['formulas', 'check', kind, settled, names],
    queryFn: () => formulasApi.check({ kind, names, text: settled }),
    enabled: settled.trim() !== '',
    staleTime: Infinity,
    gcTime: 60_000,
    retry: false,
  });
  return settled === text && text.trim() !== '' ? (data ?? null) : null;
}

export const useFormulaDraft = () => useMutation({ mutationFn: formulasApi.draft });
