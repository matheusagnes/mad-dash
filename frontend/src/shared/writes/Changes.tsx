/** Rows as they were and as they are, before somebody confirms and in what was written. */
import { useTranslation } from 'react-i18next';
import type { Values, WriteField } from './types';
import { say } from './values';

export interface Seen {
  do: '' | 'create' | 'update' | 'delete';
  title: string;
  before?: Values;
  after?: Values;
  /** Why the server did not accept a value, by the name of the field. */
  wrong?: Record<string, string>;
}

export function Changes({ fields, changes }: { fields: WriteField[]; changes: Seen[] }) {
  const { t, i18n } = useTranslation('writes');
  return (
    <ul className="wr-changes">
      {changes.map((change, at) => {
        const { before, after, wrong } = change;
        const shown = fields.filter(
          ({ name }) =>
            wrong?.[name] !== undefined ||
            (before && after
              ? before[name] !== after[name]
              : (before ?? after)?.[name] !== undefined),
        );
        return (
          <li key={at}>
            <h3>
              {change.title}
              {change.do === 'delete' && <span className="wr-gone">{t('removed')}</span>}
            </h3>
            {shown.length === 0 ? (
              <p className="wr-hint">{t('noFields')}</p>
            ) : (
              <table className="wr-diff">
                <thead>
                  <tr>
                    <th scope="col">{t('field')}</th>
                    {before && <th scope="col">{t('before')}</th>}
                    {after && <th scope="col">{t('after')}</th>}
                  </tr>
                </thead>
                <tbody>
                  {shown.map((field) => (
                    <tr key={field.name}>
                      <th scope="row">{field.label}</th>
                      {before && (
                        <td className="wr-before">{say(before[field.name], i18n, field.kind)}</td>
                      )}
                      {after && (
                        <td className="wr-after">
                          {field.secret ? t('hidden') : say(after[field.name], i18n, field.kind)}
                          {wrong?.[field.name] && (
                            <strong className="wr-wrong">
                              {t(`reason.${wrong[field.name]}`, { defaultValue: '' })}
                            </strong>
                          )}
                        </td>
                      )}
                    </tr>
                  ))}
                </tbody>
              </table>
            )}
          </li>
        );
      })}
    </ul>
  );
}
