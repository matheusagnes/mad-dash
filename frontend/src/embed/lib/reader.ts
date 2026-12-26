import { readerOf, type TableReader } from '@/shared/table/reading';
import { useEmbedStore } from '../store';

export function useTableReader(widgetUlid: string): TableReader {
  const cell = useEmbedStore((s) => s.cells[widgetUlid]);
  const zone = useEmbedStore((s) => s.dashboard?.timezone);
  const readTable = useEmbedStore((s) => s.readTable);
  const summarize = useEmbedStore((s) => s.summarize);
  return readerOf(widgetUlid, cell, zone, readTable, summarize);
}
