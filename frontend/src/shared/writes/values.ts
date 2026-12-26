import type { i18n as I18n } from 'i18next';
import { chosenIn, type FilterLike, type FilterValues, valueIn } from '@/shared/filters/filters';
import type { Change, Value, WriteField, WriteRecord } from './types';

/** What an input of the browser shows for a value. */
export function toInput(field: WriteField, value: Value | undefined): string {
  if (value === null || value === undefined) return '';
  const text = String(value);
  if (field.kind === 'datetime' || field.kind === 'moment') {
    return text.replace(' ', 'T').replace(/( ?)[+-]\d\d(:?\d\d)?$|Z$/, '');
  }
  return text;
}

/**
 * The value of an input. A moment keeps the offset that it had, because the input has none; without
 * one, the server takes the time zone of the organization.
 */
export function fromInput(field: WriteField, text: string, before?: Value): Value {
  if (text === '') return field.kind === 'text' && !field.nullable ? '' : null;
  if (field.kind === 'boolean') return text === 'true';
  if (field.kind === 'moment' && typeof before === 'string') {
    return text + (/([+-]\d\d(:?\d\d)?|Z)$/.exec(before)?.[0] ?? '');
  }
  return text;
}

/** The names of the values that are not as they were. */
export const changedIn = (
  fields: WriteField[],
  record: WriteRecord | undefined,
  texts: Record<string, string>,
): WriteField[] =>
  fields.filter((field) => {
    const text = texts[field.name];
    if (text === undefined) return false;
    return !record || text !== toInput(field, record.values[fields.indexOf(field)]);
  });

export interface Draft {
  do: Change['do'];
  record?: WriteRecord;
  /** By the name of the field, as they are in the inputs. */
  texts: Record<string, string>;
}

/** A draft that says nothing new is not a change. */
export function changeOf(fields: WriteField[], draft: Draft): Change | null {
  const { record } = draft;
  if (draft.do === 'delete') return { do: 'delete', key: record?.key, version: record?.version };
  const changed = changedIn(fields, record, draft.texts).filter(
    (field) => record || draft.texts[field.name] !== '',
  );
  if (changed.length === 0) return null;
  const values = Object.fromEntries(
    changed.map((field) => [
      field.name,
      fromInput(field, draft.texts[field.name]!, record?.values[fields.indexOf(field)]),
    ]),
  );
  return record
    ? { do: 'update', key: record.key, version: record.version, values }
    : { do: 'create', values };
}

const DAY = /^\d{4}-\d\d-\d\d/;

export function say(value: Value | undefined, i18n: I18n, kind?: WriteField['kind']): string {
  if (value === null || value === undefined || value === '') return i18n.t('writes:nothing');
  if (typeof value === 'boolean') return i18n.t(value ? 'filters:yes' : 'filters:no');
  if (typeof value === 'number') {
    return value.toLocaleString(i18n.language, { maximumFractionDigits: 20 });
  }
  if (kind === 'number' || kind === 'integer') {
    // As a text it keeps all the digits.
    return /^-?\d+(\.\d+)?$/.test(value)
      ? new Intl.NumberFormat(i18n.language, { maximumFractionDigits: 20 }).format(
          value as `${number}`,
        )
      : value;
  }
  if (kind !== 'date' && kind !== 'datetime' && kind !== 'moment') return value;
  // The hour stays as the database has it: only the day is in the order of the person.
  return value.replace(DAY, (day) => {
    const at = new Date(`${day}T00:00:00Z`);
    return Number.isNaN(at.getTime())
      ? day
      : at.toLocaleDateString(i18n.language, {
          timeZone: 'UTC',
          day: '2-digit',
          month: '2-digit',
          year: 'numeric',
        });
  });
}

/** Which rows the filters of a dashboard leave, by the columns that a card gives to them. */
export function whereOf(
  limits: Record<string, string> | undefined,
  filters: FilterLike[],
  values: FilterValues,
): Record<string, string[]> {
  const where: Record<string, string[]> = {};
  for (const [key, column] of Object.entries(limits ?? {})) {
    const filter = filters.find((one) => one.key === key);
    const chosen = filter ? chosenIn(filter, valueIn(values, filter)) : [];
    if (chosen.length > 0) where[column] = chosen;
  }
  return where;
}

/** An id that the server knows the same request by, if it has to be sent again. */
export function newRequest(): string {
  const bytes = crypto.getRandomValues(new Uint8Array(16));
  return [...bytes].map((byte) => byte.toString(16).padStart(2, '0')).join('');
}

export interface Failure {
  code: string;
  details: Record<string, unknown>;
}

/** The errors of the studio and of the embed are of different classes with the same parts. */
export function failureOf(error: unknown): Failure {
  const { code, details } = (error ?? {}) as Partial<Failure>;
  return { code: typeof code === 'string' ? code : 'http.unexpected', details: details ?? {} };
}
