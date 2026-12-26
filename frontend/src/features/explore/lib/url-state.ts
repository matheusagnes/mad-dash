/**
 * Question ⇄ URL, and the sessionStorage fallback.
 *
 * WIRE FORMAT. `/explore?q=<token>`, where `<token>` is base64url of a UTF-8
 * JSON array with positional members and one-letter step tags:
 *
 *   [1, [srcKind, datasetUlid, dataSourceUlid, table], viz, [step, …]]
 *
 *   step := ['f', field, fieldType, op, value, value2]   filter
 *         | ['w', segment]                                conditions of the model
 *         | ['g', field, bucket, step?]                   group by
 *         | ['a', metric]                                 aggregate
 *         | ['c', calculation]                            calculate
 *         | ['s', ref, dir]                               sort
 *         | ['l', n]                                      limit
 *         | ['x', column]                                 a field of the question
 *         | ['m', measure]                                a metric of the question
 *         | ['j', join]                                   another source
 *         | ['n']                                         what follows is about the answer so far
 *
 * The source of a saved question has its ulid after the table.
 *
 * After the steps comes the saved widget that the question is from, when there is one, and
 * after the values of a filter the parameter that gives them.
 *
 * The leading `1` is the format version: a token written by an older studio
 * either parses or is refused whole (never half-applied). Step ids are NOT on
 * the wire — they are per-session row identity, so parsing re-mints them
 * positionally (`s0`, `s1`, …), which also makes the format canonical: the
 * same question always encodes to the same token.
 *
 * Base64url (not percent-encoded JSON) keeps a shared link short enough to
 * paste into chat, and the UTF-8 pass makes unicode filter values — a
 * customer named "田中" — survive the round trip.
 */
import { z } from 'zod';
import { calculationSchema } from '@/features/widgets/lib/calculations';
import { BUCKETS, groupingOf, type Bucket } from '@/features/widgets/lib/grouping';
import { JOIN_TYPES, MATCH_OPS, MODEL_FILTER_OPS } from '@/features/widgets/types';
import type { ModelFilterOp, WidgetParam } from '@/features/widgets/types';
import {
  FIELD_TYPES,
  METRIC_AGGS,
  type CalculatedField,
  type FieldType,
  type NamedMetric,
} from '@/features/datasets/types';
import {
  emptyQuestion,
  EXPLORE_VIZ,
  type ExploreQuestion,
  type ExploreSourceKind,
  type ExploreStep,
  type ExploreViz,
} from '../types';

/** The query-string parameter carrying the whole question. */
export const QUESTION_PARAM = 'q';

/** Where a refresh recovers an unsaved question from. */
export const SESSION_KEY = 'md.explore.question';

const FORMAT_VERSION = 1;

/** Canonical id of the step at position `index` (see module docblock). */
export const stepIdAt = (index: number): string => `s${index}`;

// ---- base64url over UTF-8 ----

function encodeToken(json: string): string {
  const bytes = new TextEncoder().encode(json);
  let binary = '';
  for (const byte of bytes) binary += String.fromCharCode(byte);
  return btoa(binary).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '');
}

function decodeToken(token: string): string | null {
  try {
    const padded = token.replace(/-/g, '+').replace(/_/g, '/');
    const binary = atob(padded + '='.repeat((4 - (padded.length % 4)) % 4));
    const bytes = new Uint8Array(binary.length);
    for (let i = 0; i < binary.length; i++) bytes[i] = binary.charCodeAt(i);
    return new TextDecoder().decode(bytes);
  } catch {
    return null;
  }
}

// ---- encode ----

function encodeStep(step: ExploreStep): unknown[] {
  switch (step.kind) {
    case 'filter':
      return [
        'f',
        step.field,
        step.fieldType,
        step.op,
        step.value,
        step.value2,
        ...(step.param ? [step.param] : []),
      ];
    case 'segment':
      return ['w', step.segment];
    case 'group':
      return ['g', step.field, step.bucket ?? '', ...(step.step !== undefined ? [step.step] : [])];
    case 'aggregate':
      return ['a', step.metric];
    case 'calculate':
      return ['c', step.calculation];
    case 'sort':
      return ['s', step.ref, step.dir];
    case 'limit':
      return ['l', step.n];
    case 'column':
      return ['x', step.column];
    case 'measure':
      return ['m', step.measure];
    case 'join':
      return ['j', step.join];
    case 'next':
      return ['n'];
  }
}

/** The token for `?q=` — always defined, even for an untouched question. */
export function encodeQuestion(question: ExploreQuestion): string {
  const { source } = question;
  return encodeToken(
    JSON.stringify([
      FORMAT_VERSION,
      [
        source.kind,
        source.datasetUlid ?? '',
        source.dataSourceUlid ?? '',
        source.table ?? '',
        ...(source.questionUlid ? [source.questionUlid] : []),
      ],
      question.viz,
      question.steps.map(encodeStep),
      ...(question.widget ? [question.widget] : []),
    ]),
  );
}

// ---- decode ----

const name = z.string().min(1);

// Loose on purpose: what else they have is for the server, which checks all of it.
const paramSchema = z.looseObject({ name }) as unknown as z.ZodType<WidgetParam>;
const columnSchema = z.looseObject({
  name,
  label: name,
  type: z.enum(FIELD_TYPES),
  expression: name,
}) as unknown as z.ZodType<CalculatedField>;
const measureSchema = z.union([
  z.looseObject({ name, label: name, agg: z.enum(METRIC_AGGS), field: name }),
  z.looseObject({ name, label: name, expression: name }),
]) as unknown as z.ZodType<NamedMetric>;

const joinSchema = z.looseObject({
  name,
  label: z.string().optional(),
  type: z.enum(JOIN_TYPES),
  source: z.object({
    model: name.optional(),
    widget: name.optional(),
    table: name.optional(),
  }),
  on: z.array(z.object({ left: name, op: z.enum(MATCH_OPS), right: name })).min(1),
});

const asString = (value: unknown): string => (typeof value === 'string' ? value : '');
const asNullable = (value: unknown): string | null => {
  const text = asString(value);
  return text === '' ? null : text;
};

const oneOf = <T extends string>(value: unknown, allowed: readonly T[]): T | null =>
  typeof value === 'string' && (allowed as readonly string[]).includes(value) ? (value as T) : null;

function decodeStep(raw: unknown, index: number): ExploreStep | null {
  if (!Array.isArray(raw)) return null;
  const id = stepIdAt(index);
  switch (raw[0]) {
    case 'f': {
      const field = asString(raw[1]);
      const fieldType = oneOf<FieldType>(raw[2], FIELD_TYPES);
      const op = oneOf<ModelFilterOp>(raw[3], MODEL_FILTER_OPS);
      if (field === '' || fieldType === null || op === null) return null;
      const param = paramSchema.safeParse(raw[6]);
      return {
        id,
        kind: 'filter',
        field,
        fieldType,
        op,
        value: asString(raw[4]),
        value2: asString(raw[5]),
        ...(param.success ? { param: param.data } : {}),
      };
    }
    case 'w': {
      const segment = asString(raw[1]);
      return segment === '' ? null : { id, kind: 'segment', segment };
    }
    case 'g': {
      const field = asString(raw[1]);
      if (field === '') return null;
      const step = typeof raw[3] === 'number' ? raw[3] : undefined;
      const bucket = oneOf<Bucket>(raw[2], BUCKETS);
      return { id, kind: 'group', field, ...groupingOf({ bucket: bucket ?? undefined, step }) };
    }
    case 'a': {
      const metric = asString(raw[1]);
      return metric === '' ? null : { id, kind: 'aggregate', metric };
    }
    case 'c': {
      const calculation = calculationSchema.safeParse(raw[1]);
      return calculation.success ? { id, kind: 'calculate', calculation: calculation.data } : null;
    }
    case 's': {
      const ref = asString(raw[1]);
      const dir = oneOf<'asc' | 'desc'>(raw[2], ['asc', 'desc']);
      return ref === '' || dir === null ? null : { id, kind: 'sort', ref, dir };
    }
    case 'l': {
      const n = typeof raw[1] === 'number' && Number.isFinite(raw[1]) ? Math.trunc(raw[1]) : 0;
      return n >= 1 ? { id, kind: 'limit', n } : null;
    }
    case 'x': {
      const column = columnSchema.safeParse(raw[1]);
      return column.success ? { id, kind: 'column', column: column.data } : null;
    }
    case 'm': {
      const measure = measureSchema.safeParse(raw[1]);
      return measure.success ? { id, kind: 'measure', measure: measure.data } : null;
    }
    case 'j': {
      const join = joinSchema.safeParse(raw[1]);
      return join.success ? { id, kind: 'join', join: join.data } : null;
    }
    case 'n':
      return { id, kind: 'next' };
    default:
      return null;
  }
}

/**
 * A question from a `?q=` token — null when the token is absent, corrupt or
 * written in a format this studio does not know. Individual steps that no
 * longer parse are dropped rather than failing the whole link: a shared
 * question should still open, minus what got lost.
 */
export function decodeQuestion(token: string | null | undefined): ExploreQuestion | null {
  if (typeof token !== 'string' || token === '') return null;
  const json = decodeToken(token);
  if (json === null) return null;

  let parsed: unknown;
  try {
    parsed = JSON.parse(json);
  } catch {
    return null;
  }

  if (!Array.isArray(parsed) || parsed[0] !== FORMAT_VERSION) return null;
  const [, rawSource, rawViz, rawSteps, rawWidget] = parsed;
  if (!Array.isArray(rawSource)) return null;

  const kind = oneOf<ExploreSourceKind>(rawSource[0], ['dataset', 'table', 'question']);
  if (kind === null) return null;

  const question = emptyQuestion();
  question.source = {
    kind,
    datasetUlid: asNullable(rawSource[1]),
    dataSourceUlid: asNullable(rawSource[2]),
    table: asNullable(rawSource[3]),
    ...(asString(rawSource[4]) !== '' ? { questionUlid: asString(rawSource[4]) } : {}),
  };
  const widget = asString(rawWidget);
  if (widget !== '') question.widget = widget;
  question.viz = oneOf<ExploreViz>(rawViz, EXPLORE_VIZ) ?? 'table';
  question.steps = (Array.isArray(rawSteps) ? rawSteps : [])
    .map((raw, index) => decodeStep(raw, index))
    .filter((step): step is ExploreStep => step !== null)
    // Re-index after dropping: ids stay canonical and collision-free.
    .map((step, index) => ({ ...step, id: stepIdAt(index) }));

  return question;
}

/** Re-mints every step id positionally — the shape a decode always returns. */
export function withCanonicalIds(question: ExploreQuestion): ExploreQuestion {
  return {
    ...question,
    steps: question.steps.map((step, index) => ({ ...step, id: stepIdAt(index) })),
  };
}

// ---- sessionStorage (survives a refresh, not a new tab) ----

function storage(): Storage | null {
  try {
    return typeof sessionStorage === 'undefined' ? null : sessionStorage;
  } catch {
    return null; // storage disabled by the browser — exploring still works
  }
}

export function saveSession(question: ExploreQuestion): void {
  storage()?.setItem(SESSION_KEY, encodeQuestion(question));
}

export function loadSession(): ExploreQuestion | null {
  const token = storage()?.getItem(SESSION_KEY);
  return decodeQuestion(token ?? null);
}

export function clearSession(): void {
  storage()?.removeItem(SESSION_KEY);
}
