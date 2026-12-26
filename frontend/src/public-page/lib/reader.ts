import { readerOf, type TableReader } from '@/shared/table/reading';
import { usePublicStore } from '../store';

export function useTableReader(widgetUlid: string): TableReader {
  const cell = usePublicStore((s) => s.cells[widgetUlid]);
  const zone = usePublicStore((s) => s.dashboard?.timezone);
  const readTable = usePublicStore((s) => s.readTable);
  const summarize = usePublicStore((s) => s.summarize);
  return readerOf(widgetUlid, cell, zone, readTable, summarize);
}
