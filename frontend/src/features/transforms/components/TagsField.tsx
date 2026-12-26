import { X } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';

/** The server keeps a label like this, so the same word is one label. */
const tagOf = (text: string) => text.trim().replace(/\s+/g, ' ').toLowerCase().slice(0, 40);

export function Tags({ tags }: { tags: string[] }) {
  return tags.map((tag) => (
    <Badge key={tag} variant="secondary" className="max-w-full break-all">
      {tag}
    </Badge>
  ));
}

export function TagsField({
  id,
  label,
  hint,
  value,
  known,
  onChange,
}: {
  id: string;
  label: string;
  hint: string;
  value: string[];
  known: string[];
  onChange: (tags: string[]) => void;
}) {
  const { t } = useTranslation('transforms');
  const [text, setText] = useState('');
  const add = (written: string) => {
    const added = written.split(',').map(tagOf).filter(Boolean);
    onChange([...new Set([...value, ...added])].slice(0, 20));
    setText('');
  };
  const others = [...new Set(known)].filter((tag) => !value.includes(tag)).sort();

  return (
    <div className="flex flex-col gap-1.5">
      <Label htmlFor={id}>{label}</Label>
      {value.length > 0 && (
        <ul className="flex flex-wrap gap-1.5">
          {value.map((tag) => (
            <li key={tag}>
              <Badge variant="secondary" className="gap-1 break-all pr-1">
                {tag}
                <button
                  type="button"
                  aria-label={t('tags.remove', { tag })}
                  className="rounded p-0.5 hover:bg-background focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
                  onClick={() => onChange(value.filter((one) => one !== tag))}
                >
                  <X aria-hidden className="h-3 w-3" />
                </button>
              </Badge>
            </li>
          ))}
        </ul>
      )}
      <div className="flex gap-2">
        <Input
          id={id}
          maxLength={200}
          value={text}
          placeholder={t('tags.placeholder')}
          aria-describedby={`${id}-hint`}
          onChange={(event) => setText(event.target.value)}
          onKeyDown={(event) => {
            if ((event.key === 'Enter' || event.key === ',') && !event.nativeEvent.isComposing) {
              event.preventDefault();
              add(text);
            }
          }}
          // What was typed and not added would be lost with the save.
          onBlur={() => add(text)}
        />
      </div>
      {others.length > 0 && (
        <div className="flex flex-wrap gap-1.5">
          {others.map((tag) => (
            <Button
              key={tag}
              type="button"
              variant="outline"
              size="sm"
              className="h-7 max-w-full"
              aria-label={t('tags.add', { tag })}
              onClick={() => add(tag)}
            >
              <span className="truncate">+ {tag}</span>
            </Button>
          ))}
        </div>
      )}
      <p id={`${id}-hint`} className="text-xs text-muted-foreground">
        {hint}
      </p>
    </div>
  );
}
