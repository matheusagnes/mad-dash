import { DataTable } from '../blocks/DataTable';
import type { TableBlock } from '../blocks/types';

/** What somebody wrote in a small spreadsheet, for the studio, an embed and a public link. The
 *  server calculated it. */
export function SheetCard({ title, block }: { title: string; block: TableBlock }) {
  return <DataTable block={{ ...block, title: title || undefined }} />;
}
