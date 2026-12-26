import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { errorText } from '@/lib/error-text';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Label } from '@/shared/ui/label';
import { type Post, type PostNote, useNotePost } from './api';
import { area } from './styles';
import { sayMoment } from './zone';

/** What people say of a post. An approval is of the content that was on the screen. */
export function Notes({ post, isDirty, zone }: { post: Post; isDirty: boolean; zone: string }) {
  const { t, i18n } = useTranslation('posts');
  const note = useNotePost(post.ulid);
  const [text, setText] = useState('');
  const [isShared, setIsShared] = useState(false);
  const id = useId();
  const say = (kind: PostNote['kind']) =>
    note.mutate(
      { kind, text: text.trim(), digest: post.digest, shared: isShared },
      { onSuccess: () => setText('') },
    );
  const isEmpty = text.trim() === '';
  const busy = note.isPending || isDirty;

  return (
    <section aria-labelledby={`${id}-title`} className="flex flex-col gap-3">
      <h2 id={`${id}-title`} className="text-base font-semibold">
        {t('notes.title')}
      </h2>
      {post.notes.length === 0 && (
        <p className="text-sm text-muted-foreground">{t('notes.empty')}</p>
      )}
      {post.notes.length > 0 && (
        <ol className="divide-y divide-border rounded-lg border">
          {post.notes.map((one) => (
            <li key={one.ulid} className="px-3 py-2 text-sm">
              <p className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
                <span className="font-medium text-foreground">{one.author}</span>
                {one.createdAt && sayMoment(one.createdAt, i18n.language, zone)}
                {one.kind !== 'comment' && (
                  <Badge variant="outline">{t(`notes.kinds.${one.kind}`)}</Badge>
                )}
                {one.viaLink && <Badge variant="secondary">{t('notes.viaLink')}</Badge>}
                {one.shared && <span>{t('notes.wasShared')}</span>}
                {!one.current && <span>{t('notes.before')}</span>}
              </p>
              {one.text !== '' && (
                <p className="mt-1 whitespace-pre-wrap break-words">{one.text}</p>
              )}
            </li>
          ))}
        </ol>
      )}
      <div className="flex flex-col gap-1.5">
        <Label htmlFor={`${id}-text`}>{t('notes.write')}</Label>
        <textarea
          id={`${id}-text`}
          rows={2}
          maxLength={5000}
          className={area}
          value={text}
          onChange={(event) => setText(event.target.value)}
        />
        <label className="flex items-center gap-2 text-xs text-muted-foreground">
          <input
            type="checkbox"
            checked={isShared}
            onChange={(event) => setIsShared(event.target.checked)}
          />
          {t('notes.share')}
        </label>
      </div>
      {isDirty && <p className="text-xs text-muted-foreground">{t('notes.saveFirst')}</p>}
      {note.isError && (
        <p role="alert" className="text-sm text-destructive">
          {errorText(note.error, t('notes.failed'))}
        </p>
      )}
      <div className="flex flex-wrap gap-2">
        <Button
          size="sm"
          variant="outline"
          disabled={busy || isEmpty}
          onClick={() => say('comment')}
        >
          {t('notes.comment')}
        </Button>
        <Button size="sm" variant="outline" disabled={busy} onClick={() => say('asked')}>
          {t('notes.ask')}
        </Button>
        <Button size="sm" variant="outline" disabled={busy} onClick={() => say('approved')}>
          {t('notes.approve')}
        </Button>
        <Button
          size="sm"
          variant="outline"
          disabled={busy || isEmpty}
          onClick={() => say('changes')}
        >
          {t('notes.change')}
        </Button>
      </div>
    </section>
  );
}
