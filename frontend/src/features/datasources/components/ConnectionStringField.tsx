/** Fills in the form from the address of a database as other programs write it. */
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { readConnectionString, type ReadConnection } from '../lib/connection-string';

export function ConnectionStringField({ onRead }: { onRead: (read: ReadConnection) => void }) {
  const { t } = useTranslation('connections');
  const id = useId();
  const [text, setText] = useState('');
  const [result, setResult] = useState<'filled' | 'unknown' | null>(null);

  // It has a password, so it is gone from the screen as soon as it is read, understood or not.
  const read = (value: string) => {
    setText('');
    if (value.trim() === '') return;
    const found = readConnectionString(value);
    setResult(found ? 'filled' : 'unknown');
    if (found) onRead(found);
  };

  return (
    <div className="flex flex-col gap-2">
      <Label htmlFor={id}>{t('connectionString.label')}</Label>
      <div className="flex gap-2">
        <Input
          id={id}
          value={text}
          autoComplete="off"
          spellCheck={false}
          placeholder="postgres://…"
          aria-describedby={`${id}-hint`}
          onChange={(event) => setText(event.target.value)}
          onPaste={(event) => {
            event.preventDefault();
            read(event.clipboardData.getData('text'));
          }}
          onKeyDown={(event) => {
            if (event.key === 'Enter') {
              event.preventDefault();
              read(text);
            }
          }}
        />
        {text !== '' && (
          <Button type="button" variant="outline" onClick={() => read(text)}>
            {t('connectionString.fill')}
          </Button>
        )}
      </div>
      <p id={`${id}-hint`} className="text-xs text-muted-foreground">
        {t('connectionString.hint')}
      </p>
      <p
        role="status"
        className={
          result === 'unknown' ? 'text-sm text-destructive' : 'text-sm text-muted-foreground'
        }
      >
        {result && t(`connectionString.${result}`)}
      </p>
    </div>
  );
}
