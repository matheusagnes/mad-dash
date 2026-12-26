/** What the server says of a table or a procedure that somebody may write in. */
export interface WriteField {
  name: string;
  label: string;
  help?: string;
  kind:
    | 'text'
    | 'integer'
    | 'number'
    | 'boolean'
    | 'date'
    | 'datetime'
    | 'moment'
    | 'time'
    | 'uuid'
    | 'json';
  key?: boolean;
  /** When a person chooses its value: never, in a new row, or always. */
  change: 'never' | 'create' | 'always';
  nullable?: boolean;
  required?: boolean;
  options?: string[];
  min?: number;
  max?: number;
  maxLength?: number;
  secret?: boolean;
}

export interface WriteTarget {
  ulid: string;
  kind: 'table' | 'procedure';
  name: string;
  description: string | null;
  fields: WriteField[];
  /** Fields that a new row has by itself, because the person only sees the rows with that value. */
  held?: string[];
  create: boolean;
  update: boolean;
  delete: boolean;
  /** In one action. */
  mostRows: number;
  /** Why nothing can be written now. */
  unwritable?: 'engine' | 'login';
}

export type Value = string | number | boolean | null;

export interface WriteRecord {
  key: Value[];
  /** Goes back with the change, which is refused when somebody else changed the row first. */
  version: string;
  values: Value[];
}

export interface RecordsPage {
  rows: WriteRecord[];
  page: number;
  more: boolean;
}

export type Values = Record<string, Value>;

export interface Change {
  do: 'create' | 'update' | 'delete';
  key?: Value[];
  version?: string;
  values?: Values;
}

export interface Written {
  ulid: string;
  kind: 'rows' | 'call' | 'undo';
  status: 'pending' | 'done' | 'unknown' | 'failed';
  by: string | null;
  at: string | null;
  entries: { do: '' | Change['do']; key?: Value[]; before?: Values; after?: Values }[];
  undoable: boolean;
  undone: boolean;
}

export interface Asked {
  page: number;
  search?: string;
  sort?: string;
  descending?: boolean;
  where?: Record<string, string[]>;
}

/** Each place that writes has its own way to reach the server: the studio, and an embed. */
export interface Writer {
  target(ulid: string): Promise<WriteTarget>;
  records(ulid: string, asked: Asked): Promise<RecordsPage>;
  change(ulid: string, request: string, changes: Change[]): Promise<Written>;
  call(ulid: string, request: string, values: Values): Promise<Written>;
  past(ulid: string): Promise<Written[]>;
  undo(ulid: string, change: string): Promise<Written>;
  /** The numbers of the other cards may be others now. */
  wrote(): void;
}

/** The part of the address of a list, the same for every writer. */
export function askedOf({ page, search, sort, descending, where }: Asked): string {
  const asked = new URLSearchParams({ page: String(page) });
  if (search) asked.set('search', search);
  if (sort) asked.set('sort', sort);
  if (descending) asked.set('descending', '1');
  for (const [column, values] of Object.entries(where ?? {})) {
    for (const value of values) asked.append(`where[${column}][]`, value);
  }
  return String(asked);
}
