/** What was written in a table, and the way back. */
import { useCallback, useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Changes } from './Changes';
import { Sheet } from './Sheet';
import { failureText } from './texts';
import type { WriteField, Writer, Written } from './types';
import { type Failure, failureOf } from './values';

interface Props {
  ulid: string;
  fields: WriteField[];
  writer: Writer;
  onUndone: () => void;
  onClose: () => void;
}

export function PastSheet({ ulid, fields, writer, onUndone, onClose }: Props) {
  const { t, i18n } = useTranslation('writes');
  const [past, setPast] = useState<Written[] | null>(null);
  const [failure, setFailure] = useState<Failure | null>(null);
  const [busy, setBusy] = useState(false);
  const [undone, setUndone] = useState(false);

  const load = useCallback(
    () =>
      writer.past(ulid).then(setPast, (error: unknown) => {
        setFailure(failureOf(error));
      }),
    [writer, ulid],
  );
  useEffect(() => {
    void load();
  }, [load]);

  const undo = async (change: string) => {
    setBusy(true);
    setFailure(null);
    setUndone(false);
    try {
      await writer.undo(ulid, change);
      setUndone(true);
      onUndone();
      await load();
    } catch (error) {
      setFailure(failureOf(error));
    } finally {
      setBusy(false);
    }
  };
  const when = new Intl.DateTimeFormat(i18n.language, { dateStyle: 'short', timeStyle: 'short' });
  const did = ({ entries }: Written, what: 'create' | 'update' | 'delete') => {
    const count = entries.filter((entry) => entry.do === what).length;
    return count > 0 ? [t(`did_${what}`, { count })] : [];
  };

  return (
    <Sheet title={t('past')} busy={busy} onClose={onClose}>
      {undone && <p role="status">{t('undoDone')}</p>}
      {failure && (
        <p role="alert" className="wr-error">
          {t(past ? failureText(failure.code, failure.details) : 'failed')}
        </p>
      )}
      {!past && !failure && <p role="status">{t('loading')}</p>}
      {past?.length === 0 && <p>{t('pastEmpty')}</p>}
      <ul className="wr-past">
        {past?.map((change) => (
          <li key={change.ulid}>
            <div className="wr-past-head">
              <span>
                <strong>
                  {change.kind === 'call'
                    ? t('did_call')
                    : [
                        ...did(change, 'create'),
                        ...did(change, 'update'),
                        ...did(change, 'delete'),
                      ].join(', ')}
                </strong>
                <span className="wr-help">
                  {t('by', {
                    who: change.by ?? t('someone'),
                    when: change.at ? when.format(new Date(change.at)) : '',
                  })}
                  {change.kind === 'undo' && ` · ${t('kind_undo')}`}
                  {change.status !== 'done' && ` · ${t(`status_${change.status}`)}`}
                  {change.undone && ` · ${t('undone')}`}
                </span>
              </span>
              {change.undoable && (
                <button
                  type="button"
                  className="wr-btn"
                  disabled={busy}
                  onClick={() => void undo(change.ulid)}
                >
                  {t('undo')}
                </button>
              )}
            </div>
            <details>
              <summary>
                {t('before')} / {t('after')}
              </summary>
              <Changes
                fields={fields}
                changes={change.entries.map((entry) => ({
                  do: '',
                  title: entry.key?.join(' · ') ?? '',
                  before: entry.before,
                  after: entry.after,
                }))}
              />
            </details>
          </li>
        ))}
      </ul>
    </Sheet>
  );
}
