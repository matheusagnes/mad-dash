import { useMutation, useQuery } from '@tanstack/react-query';
import { useEffect, useRef, useState } from 'react';
import { ApiError } from '@/lib/http';
import { transformsApi } from '../api';
import type { Flow } from './flow';

const EMPTY: Flow = { blocks: [], result: '' };
/** While somebody types in a block. */
const PAUSE = 400;

/** What is still missing in the blocks, as the server says it. */
export interface Unfinished {
  reason: string;
  block: string;
}

export interface Drawing {
  flow: Flow | null;
  error: unknown;
  retry: () => void;
  change: (flow: Flow) => void;
  /** The query is not the one of these blocks yet. */
  isBehind: boolean;
  unfinished: Unfinished | null;
  failed: unknown;
  loose: string[];
  /** Somebody changed the query itself, and the blocks are read of it again. */
  forget: () => void;
}

/** Whether a query was written by the blocks, by how it begins. */
export const isDrawn = (sql: string) => sql === '' || /^(WITH "|SELECT \* FROM ")/.test(sql);

/**
 * The blocks of a query, while the page is open. The query is what is saved: every change of the blocks
 * writes it again, and blocks that are not finished leave it as it was.
 */
export function useDrawing(sql: string, onSql: (sql: string) => void, isShown: boolean): Drawing {
  const [changed, setChanged] = useState<Flow | null>(null);
  const [isBehind, setBehind] = useState(false);
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined);
  const turn = useRef(0);
  const read = useQuery({
    queryKey: ['transforms', 'flow', sql],
    queryFn: () => transformsApi.flow(sql),
    enabled: isShown && changed === null && sql.trim() !== '',
    staleTime: Infinity,
    gcTime: 60_000,
  });
  const write = useMutation({ mutationFn: transformsApi.flowSql });
  useEffect(() => () => clearTimeout(timer.current), []);

  const change = (flow: Flow) => {
    setChanged(flow);
    setBehind(true);
    clearTimeout(timer.current);
    turn.current += 1;
    const mine = turn.current;
    timer.current = setTimeout(() => {
      if (flow.blocks.length === 0) {
        write.reset();
        setBehind(false);
        onSql('');
        return;
      }
      write.mutate(flow, {
        onSuccess: (written) => {
          if (mine !== turn.current) return; // there is a newer one
          setBehind(false);
          onSql(written.sql);
        },
      });
    }, PAUSE);
  };
  const forget = () => {
    clearTimeout(timer.current);
    turn.current += 1;
    write.reset();
    setChanged(null);
    setBehind(false);
  };

  const { reason, block } =
    write.error instanceof ApiError && write.error.code === 'transform.invalid'
      ? (write.error.details ?? {})
      : {};
  const unfinished =
    changed && typeof reason === 'string' ? { reason, block: String(block ?? '') } : null;
  return {
    flow: changed ?? (sql.trim() === '' ? EMPTY : (read.data ?? null)),
    error: read.error,
    retry: () => void read.refetch(),
    change,
    isBehind,
    unfinished,
    failed: unfinished ? null : write.error,
    loose: changed ? (write.data?.loose ?? []) : [],
    forget,
  };
}
