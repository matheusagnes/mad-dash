import { useEffect, useId, useRef, useState, type KeyboardEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { cn } from '@/lib/cn';
import { errorText } from '@/lib/error-text';
import { Button } from '@/shared/ui/button';
import { Checkbox } from '@/shared/ui/checkbox';
import type { Person } from '../api';
import { insertMention, mentionedIn, typedMention } from '../lib/mentions';
import { usePeople } from '../queries';

const MAX_LENGTH = 4000;

interface Props {
  dashboard: string;
  draft: boolean;
  /** Which conversation it goes to, for the list of who may be mentioned. */
  about?: string;
  replyTo?: string;
  label: string;
  submit: string;
  /** To change a comment. */
  first?: { text: string; people: Person[] };
  /** The customer that a new conversation may be shared with. */
  customer?: Person | null;
  /** Who else reads it. */
  warning?: string;
  /** The people of a customer do not mention anybody. */
  canMention: boolean;
  onSend: (sent: { text: string; mentions?: string[]; shared?: boolean }) => Promise<unknown>;
  onCancel?: () => void;
}

export function CommentForm({
  dashboard,
  draft,
  about,
  replyTo,
  label,
  submit,
  first,
  customer,
  warning,
  canMention,
  onSend,
  onCancel,
}: Props) {
  const { t } = useTranslation('comments');
  const id = useId();
  const field = useRef<HTMLTextAreaElement>(null);
  const nextCaret = useRef<number | null>(null);
  const [text, setText] = useState(first?.text ?? '');
  const [people, setPeople] = useState<Person[]>(first?.people ?? []);
  const [typed, setTyped] = useState<{ from: number; search: string } | null>(null);
  const [at, setAt] = useState(0);
  const [isShared, setShared] = useState(false);
  const [isSending, setSending] = useState(false);
  const [failed, setFailed] = useState<string | null>(null);

  const search = useSettled(typed?.search ?? null);
  const found = usePeople(
    dashboard,
    canMention && typed && search !== null ? { search, about, replyTo, draft } : null,
  );
  const choices = typed ? (found.data ?? []) : [];
  const active = Math.min(at, choices.length - 1);

  useEffect(() => {
    if (nextCaret.current === null) return;
    field.current?.setSelectionRange(nextCaret.current, nextCaret.current);
    nextCaret.current = null;
  }, [text]);

  const look = (written: string, caret: number) => {
    setTyped(canMention ? typedMention(written, caret) : null);
    setAt(0);
  };

  const choose = (person: Person) => {
    if (!typed) return;
    const caret = field.current?.selectionStart ?? text.length;
    const next = insertMention(text, typed.from, caret, person);
    nextCaret.current = next.caret;
    setText(next.text);
    setPeople((before) => [...before, person]);
    setTyped(null);
    field.current?.focus();
  };

  const send = async () => {
    if (!text.trim() || isSending) return;
    setSending(true);
    setFailed(null);
    try {
      await onSend({
        text,
        ...(canMention ? { mentions: mentionedIn(text, people) } : {}),
        ...(customer && isShared ? { shared: true } : {}),
      });
      setText('');
      setPeople([]);
      setShared(false);
    } catch (error) {
      setFailed(errorText(error, t('failed')));
    } finally {
      setSending(false);
    }
  };

  const onKeyDown = (event: KeyboardEvent) => {
    if (choices.length > 0) {
      const step = { ArrowDown: 1, ArrowUp: -1 }[event.key];
      if (step) {
        event.preventDefault();
        setAt((active + step + choices.length) % choices.length);
        return;
      }
      if (event.key === 'Enter' || event.key === 'Tab') {
        event.preventDefault();
        choose(choices[active]);
        return;
      }
    }
    if (event.key === 'Escape' && typed) {
      // Only the list closes, and not the panel around it.
      event.preventDefault();
      event.stopPropagation();
      setTyped(null);
    } else if (event.key === 'Enter' && (event.metaKey || event.ctrlKey)) {
      event.preventDefault();
      void send();
    }
  };

  return (
    <form
      className="space-y-2"
      onSubmit={(event) => {
        event.preventDefault();
        void send();
      }}
    >
      <div className="relative">
        <textarea
          ref={field}
          value={text}
          maxLength={MAX_LENGTH}
          rows={first ? 3 : 2}
          aria-label={label}
          placeholder={label}
          autoFocus={first !== undefined}
          role={canMention ? 'combobox' : undefined}
          aria-autocomplete={canMention ? 'list' : undefined}
          aria-expanded={canMention ? choices.length > 0 : undefined}
          aria-controls={choices.length > 0 ? `${id}-people` : undefined}
          aria-activedescendant={choices.length > 0 ? `${id}-${active}` : undefined}
          className="block max-h-60 w-full resize-none rounded-md border bg-background px-3 py-2 text-sm [field-sizing:content] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
          onChange={(event) => {
            setText(event.target.value);
            look(event.target.value, event.target.selectionStart);
          }}
          onSelect={(event) => look(event.currentTarget.value, event.currentTarget.selectionStart)}
          onKeyDown={onKeyDown}
          onBlur={() => setTyped(null)}
        />
        {choices.length > 0 && (
          <ul
            id={`${id}-people`}
            role="listbox"
            aria-label={t('people')}
            className="absolute inset-x-0 top-full z-10 mt-1 max-h-48 overflow-y-auto rounded-md border bg-popover p-1 text-sm shadow-md"
          >
            {choices.map((person, index) => (
              <li
                key={person.ulid}
                id={`${id}-${index}`}
                role="option"
                aria-selected={index === active}
                className={cn(
                  'cursor-pointer truncate rounded px-2 py-2',
                  index === active && 'bg-secondary',
                )}
                // Before the field loses the focus, which closes the list.
                onMouseDown={(event) => {
                  event.preventDefault();
                  choose(person);
                }}
              >
                {person.name}
              </li>
            ))}
          </ul>
        )}
      </div>
      {typed && typed.search !== '' && found.isSuccess && choices.length === 0 && (
        <p role="status" className="text-xs text-muted-foreground">
          {t('nobody')}
        </p>
      )}
      {customer && (
        <label className="flex items-start gap-2 text-sm">
          <Checkbox checked={isShared} onCheckedChange={(on) => setShared(on === true)} />
          <span>{t('shareNew', { name: customer.name })}</span>
        </label>
      )}
      {warning && <p className="text-xs text-muted-foreground">{warning}</p>}
      {failed && (
        <p role="alert" className="text-sm text-destructive">
          {failed}
        </p>
      )}
      {/* A conversation that nobody is answering has no button to press. */}
      {(!replyTo || first || text) && (
        <div className="flex items-center justify-end gap-2">
          {onCancel && (
            <Button type="button" variant="ghost" size="sm" onClick={onCancel}>
              {t('common:cancel')}
            </Button>
          )}
          <Button type="submit" size="sm" disabled={!text.trim() || isSending}>
            {submit}
          </Button>
        </div>
      )}
    </form>
  );
}

/** The value after it stops changing for a moment, so that each letter is not a request. */
function useSettled(value: string | null): string | null {
  const [settled, setSettled] = useState(value);
  useEffect(() => {
    const timer = setTimeout(() => setSettled(value), 200);
    return () => clearTimeout(timer);
  }, [value]);
  return value === null ? null : settled;
}
