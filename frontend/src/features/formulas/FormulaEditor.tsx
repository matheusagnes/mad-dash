/**
 * Where every formula is written: suggestions of names and functions, what the function under
 * the cursor takes, what is wrong and where, and a first version from words. The server reads
 * the text, so nothing here can disagree with it.
 */
import {
  useEffect,
  useId,
  useImperativeHandle,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  type KeyboardEvent,
  type Ref,
} from 'react';
import { Sparkles, WandSparkles } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { useCurrentRole } from '@/features/organizations/queries';
import { cn } from '@/lib/cn';
import { ApiError, errorKey } from '@/lib/http';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import type {
  CheckedFormula,
  FormulaFunction,
  FormulaKind,
  FormulaName,
  FormulaProblem,
} from './api';
import {
  callAt,
  insertionOf,
  placeOf,
  suggestionsFor,
  wordAt,
  type Suggestion,
} from './lib/writing';
import { useCheckedFormula, useFormulaDraft, useFormulaFunctions } from './queries';

export interface FormulaWriter {
  /** Puts a text at the cursor, and what is selected between its two parts. */
  insert: (before: string, after?: string) => void;
}

const GROUPS: FormulaFunction['group'][] = ['summary', 'empty', 'text', 'date', 'number'];

export function FormulaEditor({
  ref,
  label,
  value,
  onChange,
  kind,
  names,
  placeholder,
  error,
  autoFocus,
  onChecked,
}: {
  ref?: Ref<FormulaWriter>;
  label: string;
  value: string;
  onChange: (value: string) => void;
  kind: FormulaKind;
  names: FormulaName[];
  placeholder?: string;
  /** What somebody else says of the formula, as when it is saved. */
  error?: string;
  autoFocus?: boolean;
  /** Null while nobody knows. */
  onChecked?: (checked: CheckedFormula | null) => void;
}) {
  const { t } = useTranslation('formulas');
  const id = useId();
  const input = useRef<HTMLTextAreaElement>(null);
  /** Where the cursor goes after the text changes. */
  const wanted = useRef<number | null>(null);
  const [cursor, setCursor] = useState(value.length);
  const [suggesting, setSuggesting] = useState(false);
  const [active, setActive] = useState(0);
  const all = useFormulaFunctions();
  const functions = useMemo(
    () => (all.data ?? []).filter((fn) => fn.in.includes(kind)),
    [all.data, kind],
  );
  const checked = useCheckedFormula(kind, names, value);
  const problem = checked?.problem ?? null;

  const tell = useRef(onChecked);
  useEffect(() => {
    tell.current = onChecked;
  });
  useEffect(() => tell.current?.(checked), [checked]);

  useLayoutEffect(() => {
    if (wanted.current === null) return;
    input.current?.focus();
    input.current?.setSelectionRange(wanted.current, wanted.current);
    setCursor(wanted.current);
    wanted.current = null;
  }, [value]);

  const put = (from: number, to: number, text: string, at: number) => {
    wanted.current = from + at;
    setSuggesting(false);
    onChange(value.slice(0, from) + text + value.slice(to));
  };
  const insert = (before: string, after = '') => {
    const { selectionStart: from, selectionEnd: to } = input.current ?? {
      selectionStart: value.length,
      selectionEnd: value.length,
    };
    const inside = after === '' ? '' : value.slice(from, to);
    put(from, to, before + inside + after, before.length + inside.length);
  };
  useImperativeHandle(ref, () => ({ insert }));

  const word = wordAt(value, cursor);
  const suggestions =
    suggesting && word !== null ? suggestionsFor(word.word, names, functions) : [];
  const chosen = Math.min(active, suggestions.length - 1);
  const accept = (one: Suggestion) => {
    if (word !== null) put(word.from, cursor, one.text, one.cursor);
  };

  const call = callAt(value, cursor);
  const under = functions.find((fn) => fn.name === call?.name);

  const onKeyDown = (event: KeyboardEvent) => {
    if (event.key === ' ' && event.ctrlKey) {
      event.preventDefault();
      setSuggesting(true);
      setActive(0);
      return;
    }
    if (suggestions.length === 0) return;
    const move = { ArrowDown: 1, ArrowUp: -1 }[event.key];
    if (move !== undefined) setActive((chosen + move + suggestions.length) % suggestions.length);
    else if (event.key === 'Enter' || event.key === 'Tab') accept(suggestions[chosen]);
    else if (event.key === 'Escape') {
      setSuggesting(false);
      event.stopPropagation(); // the dialog around it stays
      event.nativeEvent.stopImmediatePropagation();
    } else return;
    event.preventDefault();
  };

  const goTo = ({ details }: FormulaProblem) => {
    const from = placeOf(value, details.line, details.col);
    input.current?.focus();
    input.current?.setSelectionRange(from, from + (details.token?.length ?? 0));
    setCursor(from);
  };

  const describedBy = [(problem || error) && `${id}-problem`, under && `${id}-signature`].filter(
    Boolean,
  );

  return (
    <div className="flex min-w-0 flex-col gap-1.5">
      <div className="flex items-center justify-between gap-2">
        <Label htmlFor={id}>{label}</Label>
        <Button
          type="button"
          size="sm"
          variant="ghost"
          className="h-7 px-2 text-xs"
          disabled={checked === null || problem !== null || checked.text === value}
          onClick={() => checked && onChange(checked.text)}
        >
          <WandSparkles aria-hidden className="h-3.5 w-3.5" />
          {t('format')}
        </Button>
      </div>
      <textarea
        id={id}
        ref={input}
        rows={3}
        value={value}
        // eslint-disable-next-line jsx-a11y/no-autofocus -- after a key that asks for it
        autoFocus={autoFocus}
        onChange={(event) => {
          onChange(event.target.value);
          setCursor(event.target.selectionStart);
          setSuggesting(
            (wordAt(event.target.value, event.target.selectionStart)?.word ?? '') !== '',
          );
          setActive(0);
        }}
        onSelect={(event) => setCursor(event.currentTarget.selectionStart)}
        onKeyDown={onKeyDown}
        onBlur={() => setSuggesting(false)}
        placeholder={placeholder ?? t(`placeholder.${kind}`)}
        spellCheck={false}
        autoComplete="off"
        autoCapitalize="off"
        aria-autocomplete="list"
        aria-controls={suggestions.length > 0 ? `${id}-list` : undefined}
        aria-activedescendant={suggestions.length > 0 ? `${id}-${chosen}` : undefined}
        aria-invalid={problem !== null || error !== undefined}
        aria-describedby={describedBy.join(' ') || undefined}
        className="aria-invalid:border-destructive w-full rounded-md border border-input bg-background px-3 py-2 font-mono text-sm placeholder:text-muted-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
      />
      {suggestions.length > 0 && (
        <ul
          id={`${id}-list`}
          role="listbox"
          aria-label={t('suggestions')}
          className="max-h-44 overflow-y-auto rounded-md border border-border bg-popover text-sm shadow-sm"
        >
          {suggestions.map((one, at) => (
            <li
              key={one.key}
              id={`${id}-${at}`}
              role="option"
              aria-selected={at === chosen}
              // The text keeps the focus, and the cursor.
              onMouseDown={(event) => event.preventDefault()}
              onClick={() => accept(one)}
              className={cn(
                'flex cursor-pointer items-baseline gap-2 px-2 py-1',
                at === chosen && 'bg-accent text-accent-foreground',
              )}
            >
              <span className={cn('truncate', one.fn && 'font-mono')}>{one.label}</span>
              <span className="ml-auto truncate font-mono text-xs text-muted-foreground">
                {one.fn ? t('function') : one.detail}
              </span>
            </li>
          ))}
        </ul>
      )}
      <span className="sr-only" aria-live="polite">
        {suggestions.length > 0 && t('found', { count: suggestions.length })}
      </span>
      {under && (
        <p id={`${id}-signature`} className="text-xs text-muted-foreground">
          <Signature fn={under} argument={call?.argument} /> · {t(`functions.${under.name}`)}
        </p>
      )}
      {problem ? (
        <p id={`${id}-problem`} role="status" className="text-xs text-destructive">
          <button type="button" className="underline" onClick={() => goTo(problem)}>
            {t('at', { line: problem.details.line, col: problem.details.col })}
          </button>{' '}
          {t(`problems.${problem.details.reason}`, {
            ...problem.details,
            token: problem.details.token ?? '',
            defaultValue: problem.message,
          })}
          {typeof problem.details.suggestion === 'string' &&
            ` ${t('didYouMean', { name: problem.details.suggestion })}`}
        </p>
      ) : (
        error && (
          <p id={`${id}-problem`} role="alert" className="text-xs text-destructive">
            {error}
          </p>
        )
      )}

      <Vocabulary
        // The editor of a metric has buttons for the others already.
        names={kind === 'metric' ? [] : names}
        functions={functions}
        onPick={({ text, cursor: at }) => insert(text.slice(0, at), text.slice(at))}
      />
      <Draft kind={kind} names={names} value={value} onAccept={onChange} />
    </div>
  );
}

/** What a function takes, with the argument under the cursor in bold. */
function Signature({ fn, argument }: { fn: FormulaFunction; argument?: number }) {
  const { t } = useTranslation('formulas');
  const last = fn.arguments.length - 1;
  return (
    <span className="font-mono">
      {fn.name}(
      {fn.arguments.map((name, at) => {
        const plain = name.replace(/[?…]$/, '');
        const here = argument === at || (at === last && (argument ?? -1) > last);
        const said =
          fn.units && (plain === 'unit' || plain === 'type')
            ? fn.units.join('|')
            : t(`arguments.${plain}`);
        const text = name.endsWith('?') ? `[${said}]` : name.endsWith('…') ? `${said}…` : said;
        return (
          <span key={name}>
            {at > 0 && ', '}
            {here ? <strong className="text-foreground">{text}</strong> : text}
          </span>
        );
      })}
      )
    </span>
  );
}

/** All that a formula can say, for whoever would rather click. */
function Vocabulary({
  names,
  functions,
  onPick,
}: {
  names: FormulaName[];
  functions: FormulaFunction[];
  onPick: (piece: Pick<Suggestion, 'text' | 'cursor'>) => void;
}) {
  const { t } = useTranslation('formulas');
  const groups = GROUPS.map((group) => ({
    group,
    some: functions.filter((fn) => fn.group === group),
  })).filter(({ some }) => some.length > 0);
  return (
    <details className="text-xs">
      <summary className="cursor-pointer text-muted-foreground">{t('list')}</summary>
      <div className="mt-1.5 flex max-h-56 flex-col gap-2 overflow-y-auto rounded-md border border-border p-2">
        {names.length > 0 && (
          <section aria-label={t('names')}>
            <h4 className="font-medium">{t('names')}</h4>
            <div className="flex flex-wrap gap-1 py-1">
              {names.map((one) => (
                <button
                  key={`${one.metric} ${one.name}`}
                  type="button"
                  title={one.name}
                  onClick={() => onPick({ text: one.name, cursor: one.name.length })}
                  className="rounded border border-border px-1.5 py-0.5 hover:bg-muted"
                >
                  {one.label}
                </button>
              ))}
            </div>
          </section>
        )}
        {groups.map(({ group, some }) => (
          <section key={group} aria-label={t(`groups.${group}`)}>
            <h4 className="font-medium">{t(`groups.${group}`)}</h4>
            <ul>
              {some.map((fn) => (
                <li key={fn.name}>
                  <button
                    type="button"
                    onClick={() => onPick(insertionOf(fn))}
                    className="flex w-full flex-col items-start rounded px-1 py-0.5 text-left hover:bg-muted"
                  >
                    <Signature fn={fn} />
                    <span className="text-muted-foreground">{t(`functions.${fn.name}`)}</span>
                  </button>
                </li>
              ))}
            </ul>
          </section>
        ))}
      </div>
    </details>
  );
}

/** A formula from words. It goes to the editor only when the person takes it. */
function Draft({
  kind,
  names,
  value,
  onAccept,
}: {
  kind: FormulaKind;
  names: FormulaName[];
  value: string;
  onAccept: (text: string) => void;
}) {
  const { t } = useTranslation('formulas');
  const { t: tErrors } = useTranslation('errors');
  const { role } = useCurrentRole();
  const id = useId();
  const [open, setOpen] = useState(false);
  const [ask, setAsk] = useState('');
  const draft = useFormulaDraft();
  // The assistant is for whoever edits, as in the rest of the studio.
  if (role === null || role === 'viewer') return null;
  if (!open)
    return (
      <Button
        type="button"
        size="sm"
        variant="ghost"
        className="h-7 self-start px-2 text-xs"
        onClick={() => setOpen(true)}
      >
        <Sparkles aria-hidden className="h-3.5 w-3.5" />
        {t('draft.open')}
      </Button>
    );

  const send = () => {
    if (ask.trim() !== '' && !draft.isPending)
      draft.mutate({ kind, names, text: value, ask: ask.trim() });
  };
  const close = () => {
    setOpen(false);
    setAsk('');
    draft.reset();
  };
  return (
    <div className="flex flex-col gap-2 rounded-md border border-border p-2">
      <Label htmlFor={id} className="text-xs">
        {t('draft.ask')}
      </Label>
      <div className="flex gap-1">
        <Input
          id={id}
          // eslint-disable-next-line jsx-a11y/no-autofocus -- it opens with a click for it
          autoFocus
          value={ask}
          maxLength={1000}
          onChange={(event) => setAsk(event.target.value)}
          onKeyDown={(event) => {
            if (event.key !== 'Enter') return;
            event.preventDefault(); // it is not the form around it that is sent
            send();
          }}
          placeholder={t(`draft.example.${kind}`)}
        />
        <Button
          type="button"
          size="sm"
          onClick={send}
          disabled={ask.trim() === '' || draft.isPending}
        >
          {t(draft.isPending ? 'draft.writing' : 'draft.write')}
        </Button>
      </div>
      <p className="text-xs text-muted-foreground">{t('draft.sent')}</p>
      {draft.isError && (
        <p role="alert" className="text-xs text-destructive">
          {draft.error instanceof ApiError
            ? tErrors(errorKey(draft.error), { defaultValue: draft.error.message })
            : tErrors('http.unexpected')}
        </p>
      )}
      {draft.data && (
        <div role="status" className="flex flex-col gap-1.5">
          {value.trim() !== '' && (
            <pre className="overflow-x-auto whitespace-pre-wrap rounded bg-muted/50 p-2 text-xs text-muted-foreground line-through">
              {value}
            </pre>
          )}
          <pre className="overflow-x-auto whitespace-pre-wrap rounded bg-muted p-2 text-xs">
            {draft.data.text}
          </pre>
          <Button
            type="button"
            size="sm"
            className="self-start"
            onClick={() => {
              onAccept(draft.data.text);
              close();
            }}
          >
            {t('draft.accept')}
          </Button>
        </div>
      )}
      <Button type="button" size="sm" variant="ghost" className="self-start" onClick={close}>
        {t('draft.discard')}
      </Button>
    </div>
  );
}
