/** A button on a dashboard that adds a row or runs a procedure, after a person confirms. */
import { type FormEvent, useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Changes } from './Changes';
import { FieldInput } from './FieldInput';
import { Sheet } from './Sheet';
import { failureText } from './texts';
import type { Values, Writer, WriteTarget, Written } from './types';
import { type Failure, failureOf, fromInput, newRequest } from './values';
import './writes.css';

interface Props {
  title: string;
  text?: string;
  ulid: string;
  writer: Writer;
  /** What the filters of the dashboard say, by the name of the field. */
  where?: Record<string, string[]>;
  closed?: boolean;
  /** The one who arranges the dashboard sees it, and does not use it. */
  inert?: boolean;
}

export function ActionCard({ title, text, ulid, writer, where = {}, closed, inert }: Props) {
  const { t } = useTranslation('writes');
  const [target, setTarget] = useState<WriteTarget | null>(null);
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState<Failure | null>(null);

  if (closed) return <p className="wr-card wr-closed">{t('closed')}</p>;

  const open = async () => {
    setBusy(true);
    setFailure(null);
    try {
      setTarget(await writer.target(ulid));
    } catch (error) {
      setFailure(failureOf(error));
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="wr-card">
      {text && <p className="wr-text">{text}</p>}
      <button
        type="button"
        className="wr-btn wr-main"
        disabled={busy || inert}
        onClick={() => void open()}
      >
        {busy ? t('loading') : title}
      </button>
      {failure && (
        <p role="alert" className="wr-error">
          {t(failure.code === 'resource.not_found' ? 'closed' : 'failed')}
        </p>
      )}
      {target && (
        <ActionSheet
          title={title}
          target={target}
          writer={writer}
          where={where}
          onClose={() => setTarget(null)}
        />
      )}
    </div>
  );
}

function ActionSheet({
  title,
  target,
  writer,
  where,
  onClose,
}: {
  title: string;
  target: WriteTarget;
  writer: Writer;
  where: Record<string, string[]>;
  onClose: () => void;
}) {
  const { t } = useTranslation('writes');
  const id = useId();
  const isCall = target.kind === 'procedure';
  const fields = target.fields.filter(
    ({ name, change }) => (isCall || change !== 'never') && !target.held?.includes(name),
  );
  const [texts, setTexts] = useState<Record<string, string>>(() =>
    Object.fromEntries(
      fields.map(({ name }) => [name, where[name]?.length === 1 ? where[name][0]! : '']),
    ),
  );
  const [request, setRequest] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState<Failure | null>(null);
  const [written, setWritten] = useState<Written | null>(null);
  const wrong = (failure?.details.fields ?? {}) as Record<string, string>;
  const missing = fields.some(({ name, required }) => required && texts[name] === '');

  const values: Values = Object.fromEntries(
    fields
      .filter(({ name }) => isCall || texts[name] !== '')
      .map((field) => [field.name, fromInput(field, texts[field.name] ?? '')]),
  );
  const review = (event: FormEvent) => {
    event.preventDefault();
    if (missing) return;
    const isEmpty = !isCall && Object.keys(values).length === 0;
    setFailure(isEmpty ? { code: 'validation.failed', details: { reason: 'empty' } } : null);
    if (!isEmpty) setRequest(newRequest());
  };
  const run = async (work: () => Promise<Written>) => {
    setBusy(true);
    setFailure(null);
    try {
      setWritten(await work());
      writer.wrote();
    } catch (error) {
      const why = failureOf(error);
      setFailure(why);
      if (why.code === 'validation.failed') setRequest(null);
      if (why.code === 'write.unknown' || why.code === 'write.failed') writer.wrote();
    } finally {
      setBusy(false);
    }
  };
  const save = () =>
    run(() =>
      isCall
        ? writer.call(target.ulid, request!, values)
        : writer.change(target.ulid, request!, [{ do: 'create', values }]),
    );

  if (target.unwritable || (!isCall && !target.create)) {
    return (
      <Sheet title={title} onClose={onClose}>
        <p>{t(target.unwritable ? `unwritable_${target.unwritable}` : 'error.forbidden')}</p>
      </Sheet>
    );
  }
  const alert = failure && (
    <p role="alert" className="wr-error">
      {t(failureText(failure.code, failure.details))}
    </p>
  );
  if (written) {
    return (
      <Sheet
        title={title}
        busy={busy}
        onClose={onClose}
        foot={
          <>
            {written.undoable && (
              <button
                type="button"
                className="wr-btn"
                disabled={busy}
                onClick={() => void run(() => writer.undo(target.ulid, written.ulid))}
              >
                {t('undo')}
              </button>
            )}
            <button type="button" className="wr-btn wr-main" disabled={busy} onClick={onClose}>
              {t('close')}
            </button>
          </>
        }
      >
        <p role="status">
          {t(written.kind === 'undo' ? 'undoDone' : isCall ? 'doneCall' : 'done')}
        </p>
        {alert}
      </Sheet>
    );
  }
  if (request) {
    return (
      <Sheet
        key="review"
        title={t('reviewTitle')}
        hint={t('reviewHint')}
        busy={busy}
        onClose={onClose}
        foot={
          <>
            <button
              type="button"
              className="wr-btn"
              disabled={busy}
              onClick={() => setRequest(null)}
            >
              {t('back')}
            </button>
            <button
              type="button"
              className="wr-btn wr-main"
              disabled={busy}
              onClick={() => void save()}
            >
              {t(busy ? 'saving' : isCall ? 'confirmCall' : 'confirm')}
            </button>
          </>
        }
      >
        <Changes fields={fields} changes={[{ do: isCall ? '' : 'create', title, after: values }]} />
        {alert}
      </Sheet>
    );
  }
  return (
    <Sheet
      key="form"
      title={title}
      hint={target.description ?? undefined}
      onClose={onClose}
      foot={
        <>
          <button type="button" className="wr-btn" onClick={onClose}>
            {t('cancel')}
          </button>
          <button type="submit" form={id} className="wr-btn wr-main" disabled={missing}>
            {t('review')}
          </button>
        </>
      }
    >
      <form id={id} className="wr-form" onSubmit={review}>
        {fields.length === 0 && <p>{t('noFields')}</p>}
        {fields.map((field) => (
          <div key={field.name} className="wr-field">
            <label htmlFor={`${id}-${field.name}`}>
              {field.label}
              {field.required && <span className="wr-required"> ({t('required')})</span>}
            </label>
            <FieldInput
              id={`${id}-${field.name}`}
              field={field}
              value={texts[field.name] ?? ''}
              wrong={wrong[field.name]}
              onChange={(value) => setTexts((now) => ({ ...now, [field.name]: value }))}
            />
            {field.help && <span className="wr-help">{field.help}</span>}
            {wrong[field.name] && (
              <span id={`${id}-${field.name}-wrong`} className="wr-wrong">
                {t(`reason.${wrong[field.name]}`, { defaultValue: '' })}
              </span>
            )}
          </div>
        ))}
        {alert}
      </form>
    </Sheet>
  );
}
