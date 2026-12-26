/**
 * The blocks of a table, as backend/engine/flow writes them. Nothing here is kept: the server makes
 * the query of the blocks, and gives the blocks of a query. No React and no network.
 */

export type BlockKind = 'table' | 'filter' | 'columns' | 'calculate' | 'join' | 'group' | 'sql';

export interface Value {
  type: 'text' | 'number' | 'boolean';
  text: string;
}

export interface Condition {
  column?: string;
  op?: string;
  values?: Value[];
  /** What somebody wrote, in place of a comparison. */
  expression?: string;
}

export interface Block {
  /** Its name in the query, which the others read it by. */
  id: string;
  kind: BlockKind;
  /** A join reads two. The ones of a SQL block come from its text. */
  from: string[];
  any?: boolean;
  conditions?: Condition[];
  columns?: { name: string; as: string }[];
  calculations?: { as: string; expression: string }[];
  join?: 'left' | 'inner';
  on?: { left: string; right: string }[];
  by?: { column: string; unit?: string; as: string }[];
  summaries?: { function: string; column?: string; as: string }[];
  sql?: string;
  /** What to say of a block that is a part of a question of the explorer. */
  says?: string;
}

export interface Flow {
  blocks: Block[];
  result: string;
}

/** The blocks that somebody adds, besides the tables. */
export const STEPS = ['filter', 'columns', 'calculate', 'join', 'group', 'sql'] as const;
export type StepKind = (typeof STEPS)[number];

export const UNITS = ['day', 'week', 'month', 'quarter', 'year'] as const;
export const SUMMARIES = ['count', 'count_distinct', 'sum', 'avg', 'min', 'max', 'median'] as const;
export const OPS = [
  '=',
  '!=',
  '>',
  '>=',
  '<',
  '<=',
  'in',
  'not_in',
  'between',
  'contains',
  'starts_with',
  'ends_with',
  'is_null',
  'is_not_null',
] as const;

/** How many values a comparison takes. */
export const valuesOf = (op: string): number =>
  op === 'is_null' || op === 'is_not_null' ? 0 : op === 'between' ? 2 : 1;

export const same = (a: string, b: string) => a.toLowerCase() === b.toLowerCase();

export const find = (flow: Flow, id: string) => flow.blocks.find((block) => same(block.id, id));

export const readersOf = (flow: Flow, id: string) =>
  flow.blocks.filter((block) => block.from.some((from) => same(from, id)));

/** A name that no block has. */
export function freeId(flow: Flow, wanted: string): string {
  let id = wanted;
  for (let n = 2; find(flow, id); n += 1) id = `${wanted}_${n}`;
  return id;
}

/** Whether a block is made of another, or is that one. */
export function comesFrom(flow: Flow, id: string, other: string): boolean {
  const seen = new Set<string>();
  const goes = (at: string): boolean => {
    if (same(at, other)) return true;
    if (seen.has(at.toLowerCase())) return false;
    seen.add(at.toLowerCase());
    return (find(flow, at)?.from ?? []).some(goes);
  };
  return goes(id);
}

/** A block with all that it is made of, and nothing else. */
export const upTo = (flow: Flow, id: string): Flow => ({
  blocks: flow.blocks.filter((block) => comesFrom(flow, id, block.id)),
  result: id,
});

const change = (flow: Flow, id: string, edited: (block: Block) => Block): Flow => ({
  ...flow,
  blocks: flow.blocks.map((block) => (same(block.id, id) ? edited(block) : block)),
});

export function addTable(flow: Flow, name: string): Flow {
  if (find(flow, name)) return flow;
  const blocks: Block[] = [{ id: name, kind: 'table', from: [] }, ...flow.blocks];
  return { blocks, result: flow.result || name };
}

const NEW: Record<StepKind, Partial<Block>> = {
  filter: { conditions: [{ column: '', op: '=', values: [{ type: 'text', text: '' }] }] },
  columns: { columns: [] },
  calculate: { calculations: [{ as: '', expression: '' }] },
  join: { join: 'left', on: [{ left: '', right: '' }], columns: [] },
  group: { by: [], summaries: [] },
  sql: {},
};

/**
 * Puts a block after another. Whatever read that one reads the new one, except for a join, which the
 * person may want of what is there, and SQL, whose text says what it reads.
 */
export function addAfter(flow: Flow, after: string, kind: StepKind, id: string): Flow {
  const block: Block = {
    id,
    kind,
    from: [after],
    ...structuredClone(NEW[kind]),
    ...(kind === 'sql' ? { sql: `SELECT *\nFROM "${after.replaceAll('"', '""')}"` } : {}),
  };
  const at = flow.blocks.findIndex((one) => same(one.id, after));
  const blocks = flow.blocks.map((one) =>
    one.kind === 'sql'
      ? one
      : { ...one, from: one.from.map((from) => (same(from, after) ? id : from)) },
  );
  blocks.splice(at + 1, 0, block);
  return { blocks, result: same(flow.result, after) ? id : flow.result };
}

/** Takes a block away. Who read it reads what it read. */
export function remove(flow: Flow, id: string): Flow {
  const before = find(flow, id)?.from[0];
  const blocks = flow.blocks
    .filter((block) => !same(block.id, id))
    .map((block) =>
      block.kind === 'sql'
        ? block
        : {
            ...block,
            from: block.from.flatMap((from) => (!same(from, id) ? [from] : before ? [before] : [])),
          },
    );
  const result = same(flow.result, id) ? (before ?? blocks.at(-1)?.id ?? '') : flow.result;
  return { blocks, result };
}

/** The text of a SQL block has the names of what it reads, and is of the person. */
export const isInText = (flow: Flow, id: string) =>
  readersOf(flow, id).some((block) => block.kind === 'sql');

export function rename(flow: Flow, id: string, name: string): Flow {
  const blocks = flow.blocks.map((block) => ({
    ...block,
    id: same(block.id, id) ? name : block.id,
    from: block.from.map((from) => (same(from, id) ? name : from)),
  }));
  return { blocks, result: same(flow.result, id) ? name : flow.result };
}

/** Which block another reads, in the first place or, in a join, the second. */
export const connect = (flow: Flow, id: string, place: number, from: string): Flow =>
  change(flow, id, (block) => {
    const next = [...block.from];
    next[place] = from;
    return { ...block, from: next };
  });

export const edit = (flow: Flow, id: string, edited: Partial<Block>): Flow =>
  change(flow, id, (block) => ({ ...block, ...edited }));

/** Which blocks may be read by another without a circle. */
export const readable = (flow: Flow, id: string) =>
  flow.blocks.filter((block) => !comesFrom(flow, block.id, id));

export interface Placed {
  block: Block;
  column: number;
  row: number;
}

/**
 * Where each block goes: after all of the ones that it reads, and near them. The place is worked out
 * every time, because a place that is kept would be one more thing to lose.
 */
export function placed(flow: Flow): Placed[] {
  const columns = new Map<string, number>();
  const columnOf = (block: Block, path: string[]): number => {
    const key = block.id.toLowerCase();
    const known = columns.get(key);
    if (known !== undefined) return known;
    if (path.includes(key)) return 0; // a circle, which the server refuses
    const before = block.from.flatMap((from) => find(flow, from) ?? []);
    const column = Math.max(-1, ...before.map((one) => columnOf(one, [...path, key]))) + 1;
    columns.set(key, column);
    return column;
  };
  for (const block of flow.blocks) columnOf(block, []);

  const rows = new Map<string, number>();
  const all: Placed[] = [];
  const last = Math.max(0, ...columns.values());
  for (let column = 0; column <= last; column += 1) {
    const wanted = flow.blocks
      .filter((block) => columns.get(block.id.toLowerCase()) === column)
      .map((block, at) => {
        const near = block.from.flatMap((from) => rows.get(from.toLowerCase()) ?? []);
        const middle = near.reduce((sum, row) => sum + row, 0) / near.length;
        return { block, at: near.length > 0 ? middle : at };
      })
      .sort((a, b) => a.at - b.at);
    let free = 0;
    for (const { block, at } of wanted) {
      const row = Math.max(free, Math.round(at));
      free = row + 1;
      rows.set(block.id.toLowerCase(), row);
      all.push({ block, column, row });
    }
  }
  return all;
}

/** The blocks in the order that the rows go through them, for who reads a list. */
export function inOrder(flow: Flow): Block[] {
  const done = new Set<string>();
  const all: Block[] = [];
  const take = (block: Block) => {
    if (done.has(block.id.toLowerCase())) return;
    done.add(block.id.toLowerCase());
    for (const from of block.from) {
      const before = find(flow, from);
      if (before) take(before);
    }
    all.push(block);
  };
  flow.blocks.forEach(take);
  return all;
}

export type Arrow = 'ArrowLeft' | 'ArrowRight' | 'ArrowUp' | 'ArrowDown';

/** The block that an arrow of the keyboard goes to. */
export function beside(all: Placed[], id: string, arrow: Arrow): string | null {
  const here = all.find(({ block }) => same(block.id, id));
  if (!here) return null;
  const sideways = arrow === 'ArrowLeft' ? -1 : arrow === 'ArrowRight' ? 1 : 0;
  const down = arrow === 'ArrowUp' ? -1 : arrow === 'ArrowDown' ? 1 : 0;
  const there = all.filter(
    ({ column, row }) =>
      column === here.column + sideways && (down === 0 || Math.sign(row - here.row) === down),
  );
  const isLinked = ({ block }: Placed) =>
    block.from.some((from) => same(from, here.block.id)) ||
    here.block.from.some((from) => same(from, block.id));
  there.sort(
    (a, b) =>
      (down === 0 ? Number(isLinked(b)) - Number(isLinked(a)) : 0) ||
      Math.abs(a.row - here.row) - Math.abs(b.row - here.row),
  );
  return there[0]?.block.id ?? null;
}
