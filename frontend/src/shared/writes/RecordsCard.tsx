/** The rows of a table to edit in place. Nothing is saved until somebody reviews it. */
import { type FormEvent, useCallback, useEffect, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Changes, type Seen } from './Changes';
import { FieldInput } from './FieldInput';
import { PastSheet } from './PastSheet';
import { Sheet } from './Sheet';
import { failureText } from './texts';
import type { Change, RecordsPage, WriteField, Writer, WriteTarget } from './types';
import {
  changeOf,
  type Draft,
  type Failure,
  failureOf,
  fromInput,
  newRequest,
  say,
  toInput,
} from './values';
import './writes.css';

interface Props {
  title?: string;
  ulid: string;
  writer: Writer;
  /** What the filters of the dashboard say, by the name of the field. */
  where?: Record<string, string[]>;
  closed?: boolean;
  inert?: boolean;
}

const NONE = {};

export function RecordsCard({ title, ulid, writer, where = NONE, closed, inert = false }: Props) {
  const { t } = useTranslation('writes');
  const [target, setTarget] = useState<WriteTarget | null>(null);
  const [failed, setFailed] = useState<Failure | null>(null);
  const [attempt, setAttempt] = useState(0);
  useEffect(() => {
    if (closed) return;
    let isHere = true;
    writer.target(ulid).then(
      (found) => isHere && setTarget(found),
      (error: unknown) => isHere && setFailed(failureOf(error)),
    );
    return () => {
      isHere = false;
    };
  }, [writer, ulid, closed, attempt]);

  if (closed || failed?.code === 'resource.not_found') {
    return <p className="wr-card wr-closed">{t('closed')}</p>;
  }
  return (
    <section className="wr-card wr-records" aria-label={title ?? target?.name} inert={inert}>
      {title && <h2 className="wr-title">{title}</h2>}
      {failed ? (
        <p role="alert" className="wr-error">
          {t('failed')}{' '}
          <button
            type="button"
            className="wr-btn"
            onClick={() => {
              setFailed(null);
              setAttempt((n) => n + 1);
            }}
          >
            {t('retry')}
          </button>
        </p>
      ) : target ? (
        <Records
          // Other filters are other rows, and a draft of the ones before would be of none.
          key={JSON.stringify(where)}
          target={target}
          writer={writer}
          where={where}
        />
      ) : (
        <p role="status">{t('loading')}</p>
      )}
    </section>
  );
}

const nameOf = (key: unknown[]) => JSON.stringify(key);

function Records({
  target,
  writer,
  where,
}: {
  target: WriteTarget;
  writer: Writer;
  where: Record<string, string[]>;
}) {
  const { t, i18n } = useTranslation('writes');
  const { fields } = target;
  const [asked, setAsked] = useState({ page: 1, search: '', sort: '', descending: false });
  const [found, setFound] = useState<RecordsPage | null>(null);
  const [failed, setFailed] = useState(false);
  const [busy, setBusy] = useState(false);
  const [typed, setTyped] = useState('');
  const [drafts, setDrafts] = useState<Record<string, Draft>>({});
  const [count, setCount] = useState(0); // of the new rows, for their names
  const [reviewing, setReviewing] = useState<string | null>(null);
  const [showsPast, setShowsPast] = useState(false);
  const [said, setSaid] = useState('');

  const load = useCallback(async () => {
    setBusy(true);
    setFailed(false);
    try {
      setFound(await writer.records(target.ulid, { ...asked, where }));
    } catch {
      setFailed(true);
    } finally {
      setBusy(false);
    }
  }, [writer, target.ulid, asked, where]);
  useEffect(() => {
    // eslint-disable-next-line react-hooks/set-state-in-effect -- it asks for the rows
    void load();
  }, [load]);

  const changes = useMemo(
    () =>
      Object.entries(drafts).flatMap(([name, draft]) => {
        const change = changeOf(fields, draft);
        return change ? [{ name, draft, change }] : [];
      }),
    [drafts, fields],
  );
  const isStaged = changes.length > 0;
  const canWrite = !target.unwritable;
  const canEdit = canWrite && target.update;
  const canDelete = canWrite && target.delete;
  const added = Object.entries(drafts).filter(([, draft]) => draft.do === 'create');
  const isFixed = (field: WriteField) => target.held?.includes(field.name) ?? false;

  const write = (name: string, draft: Draft | null) =>
    setDrafts((now) => {
      const next = { ...now };
      delete next[name];
      return draft ? { ...next, [name]: draft } : next;
    });
  const type = (name: string, draft: Draft, field: WriteField, text: string) =>
    setDrafts((now) => ({
      ...now,
      [name]: { ...draft, texts: { ...draft.texts, [field.name]: text } },
    }));
  const add = () => {
    setCount(count + 1);
    const texts = Object.fromEntries(
      fields
        .filter((field) => where[field.name]?.length === 1 && !isFixed(field))
        .map((field) => [field.name, where[field.name]![0]!]),
    );
    setDrafts({ [`new ${count}`]: { do: 'create', texts }, ...drafts });
  };
  const search = (event: FormEvent) => {
    event.preventDefault();
    setAsked({ ...asked, page: 1, search: typed.trim() });
  };
  const sort = (field: string) =>
    setAsked({
      ...asked,
      page: 1,
      sort: field,
      descending: asked.sort === field && !asked.descending,
    });
  const finish = (words: string) => {
    setReviewing(null);
    setDrafts({});
    setSaid(words);
    writer.wrote();
    void load();
  };

  const cells = (name: string, draft: Draft, at: number) =>
    fields.map((field) => {
      const before = draft.record?.values[fields.indexOf(field)];
      const isOpen =
        !isFixed(field) &&
        (draft.record ? field.change === 'always' : field.change !== 'never') &&
        draft.do !== 'delete';
      return (
        <td key={field.name}>
          {isOpen ? (
            <FieldInput
              field={field}
              label={`${field.label}, ${draft.record ? t('row', { row: at + 1 }) : t('new')}`}
              value={draft.texts[field.name] ?? toInput(field, before)}
              onChange={(text) => type(name, draft, field, text)}
            />
          ) : (
            say(before, i18n, field.kind)
          )}
        </td>
      );
    });

  return (
    <>
      {target.unwritable && <p className="wr-hint">{t(`unwritable_${target.unwritable}`)}</p>}
      <div className="wr-tools">
        <form role="search" onSubmit={search}>
          <input
            type="search"
            className="wr-input"
            aria-label={t('search')}
            placeholder={t('search')}
            value={typed}
            maxLength={200}
            disabled={isStaged}
            onChange={(event) => setTyped(event.target.value)}
          />
        </form>
        <span className="wr-space" />
        <button type="button" className="wr-btn" onClick={() => setShowsPast(true)}>
          {t('history')}
        </button>
        {canWrite && target.create && (
          <button
            type="button"
            className="wr-btn wr-main"
            disabled={Object.keys(drafts).length >= target.mostRows}
            onClick={add}
          >
            {t('add')}
          </button>
        )}
      </div>
      {said && (
        <p role="status" className="wr-said">
          {said}
        </p>
      )}
      {failed && (
        <p role="alert" className="wr-error">
          {t('failed')}{' '}
          <button type="button" className="wr-btn" onClick={() => void load()}>
            {t('retry')}
          </button>
        </p>
      )}
      <div
        className="wr-scroll"
        aria-busy={busy}
        tabIndex={0}
        role="group"
        aria-label={target.name}
      >
        <table className="wr-table">
          <thead>
            <tr>
              {fields.map((field) => (
                <th
                  key={field.name}
                  scope="col"
                  aria-sort={
                    asked.sort === field.name
                      ? asked.descending
                        ? 'descending'
                        : 'ascending'
                      : undefined
                  }
                >
                  <button
                    type="button"
                    title={t('sortBy', { label: field.label })}
                    disabled={isStaged}
                    onClick={() => sort(field.name)}
                  >
                    {field.label}
                    {asked.sort === field.name && (
                      <span aria-hidden="true">{asked.descending ? ' ↓' : ' ↑'}</span>
                    )}
                  </button>
                </th>
              ))}
              {(canEdit || canDelete || added.length > 0) && <th scope="col">{t('actions')}</th>}
            </tr>
          </thead>
          <tbody>
            {added.map(([name, draft], at) => (
              <tr key={name} className="wr-row-new">
                {cells(name, draft, at)}
                <td className="wr-row-tools">
                  <button type="button" className="wr-btn" onClick={() => write(name, null)}>
                    {t('forget')}
                  </button>
                </td>
              </tr>
            ))}
            {found?.rows.map((record, at) => {
              const name = nameOf(record.key);
              const draft = drafts[name];
              const row = at + 1;
              return (
                <tr
                  key={name}
                  className={
                    draft?.do === 'delete' ? 'wr-row-gone' : draft ? 'wr-row-open' : undefined
                  }
                >
                  {draft
                    ? cells(name, draft, at)
                    : record.values.map((value, i) => (
                        <td key={i}>{say(value, i18n, fields[i]?.kind)}</td>
                      ))}
                  {(canEdit || canDelete || added.length > 0) && (
                    <td className="wr-row-tools">
                      {draft ? (
                        <button
                          type="button"
                          className="wr-btn"
                          aria-label={draft.do === 'delete' ? undefined : t('forgetRow', { row })}
                          onClick={() => write(name, null)}
                        >
                          {t(draft.do === 'delete' ? 'keep' : 'forget')}
                        </button>
                      ) : (
                        <>
                          {canEdit && (
                            <button
                              type="button"
                              className="wr-btn"
                              aria-label={t('editRow', { row })}
                              disabled={Object.keys(drafts).length >= target.mostRows}
                              onClick={() => write(name, { do: 'update', record, texts: {} })}
                            >
                              {t('edit')}
                            </button>
                          )}
                          {canDelete && (
                            <button
                              type="button"
                              className="wr-btn wr-danger"
                              aria-label={t('removeRow', { row })}
                              disabled={Object.keys(drafts).length >= target.mostRows}
                              onClick={() => write(name, { do: 'delete', record, texts: {} })}
                            >
                              {t('remove')}
                            </button>
                          )}
                        </>
                      )}
                    </td>
                  )}
                </tr>
              );
            })}
          </tbody>
        </table>
        {found?.rows.length === 0 && added.length === 0 && <p>{t('empty')}</p>}
        {!found && !failed && <p role="status">{t('loading')}</p>}
      </div>
      <div className="wr-foot">
        {isStaged ? (
          <>
            <span role="status">{t('staged', { count: changes.length })}</span>
            {Object.keys(drafts).length >= target.mostRows && (
              <span className="wr-help">{t('tooMany', { count: target.mostRows })}</span>
            )}
            <span className="wr-space" />
            <button type="button" className="wr-btn" onClick={() => setDrafts({})}>
              {t('forget')}
            </button>
            <button
              type="button"
              className="wr-btn wr-main"
              onClick={() => setReviewing(newRequest())}
            >
              {t('review')}
            </button>
          </>
        ) : (
          <>
            <span className="wr-space" />
            <button
              type="button"
              className="wr-icon"
              aria-label={t('previous')}
              disabled={asked.page === 1 || busy}
              onClick={() => setAsked({ ...asked, page: asked.page - 1 })}
            >
              ‹
            </button>
            <span>{t('page', { page: asked.page })}</span>
            <button
              type="button"
              className="wr-icon"
              aria-label={t('next')}
              disabled={!found?.more || busy}
              onClick={() => setAsked({ ...asked, page: asked.page + 1 })}
            >
              ›
            </button>
          </>
        )}
      </div>
      {reviewing && (
        <Review
          request={reviewing}
          target={target}
          writer={writer}
          changes={changes}
          rowOf={(name) => (found?.rows.findIndex(({ key }) => nameOf(key) === name) ?? -1) + 1}
          onClose={() => setReviewing(null)}
          onDone={() => finish(t('done'))}
          onReload={() => finish('')}
        />
      )}
      {showsPast && (
        <PastSheet
          ulid={target.ulid}
          fields={fields}
          writer={writer}
          onUndone={() => {
            writer.wrote();
            void load();
          }}
          onClose={() => setShowsPast(false)}
        />
      )}
    </>
  );
}

function Review({
  request,
  target,
  writer,
  changes,
  rowOf,
  onClose,
  onDone,
  onReload,
}: {
  request: string;
  target: WriteTarget;
  writer: Writer;
  changes: { name: string; draft: Draft; change: Change }[];
  rowOf: (name: string) => number;
  onClose: () => void;
  onDone: () => void;
  onReload: () => void;
}) {
  const { t } = useTranslation('writes');
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState<Failure | null>(null);
  const { fields } = target;

  const save = async () => {
    setBusy(true);
    setFailure(null);
    try {
      await writer.change(
        target.ulid,
        request,
        changes.map(({ change }) => change),
      );
      onDone();
    } catch (error) {
      setFailure(failureOf(error));
      setBusy(false);
    }
  };
  const seen: Seen[] = changes.map(({ name, draft, change }, at) => {
    const before =
      draft.record &&
      Object.fromEntries(fields.map((field, i) => [field.name, draft.record!.values[i] ?? null]));
    const after =
      draft.do === 'delete'
        ? undefined
        : {
            ...before,
            ...change.values,
            // As in the input: the offset that goes with a moment is not a change.
            ...Object.fromEntries(
              fields
                .filter(({ name }) => change.values && name in change.values)
                .map((field) => [field.name, fromInput(field, draft.texts[field.name]!)]),
            ),
          };
    return {
      do: draft.do,
      title: draft.record ? t('row', { row: rowOf(name) }) : t('new'),
      before,
      after,
      wrong:
        failure?.details.change === at
          ? (failure.details.fields as Record<string, string> | undefined)
          : undefined,
    };
  });
  // The rows here are not the ones of the database any more, so saving again would fail again.
  const isOld =
    failure !== null &&
    ['write.conflict', 'write.unknown', 'write.repeated'].includes(failure.code);

  return (
    <Sheet
      title={t('reviewTitle')}
      hint={t('reviewHint')}
      busy={busy}
      onClose={onClose}
      foot={
        <>
          <button type="button" className="wr-btn" disabled={busy} onClick={onClose}>
            {t('back')}
          </button>
          <button
            type="button"
            className="wr-btn wr-main"
            disabled={busy}
            onClick={isOld ? onReload : () => void save()}
          >
            {t(isOld ? 'error.reload' : busy ? 'saving' : 'confirm')}
          </button>
        </>
      }
    >
      {failure && (
        <p role="alert" className="wr-error">
          {t(failureText(failure.code, failure.details))}
        </p>
      )}
      <Changes fields={fields} changes={seen} />
    </Sheet>
  );
}
