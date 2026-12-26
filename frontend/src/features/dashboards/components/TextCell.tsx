// Grid cell for a text / heading / callout card: markdown rendered by the
// local, tiny renderer (lib/markdown) — dashboards deliberately do NOT pull
// the assistant's lazy react-markdown chunk to draw a note.
//
// Three variants, three looks:
//   text     boxed prose card
//   heading  a SECTION RULE — small tracked label + hairline (the cheap
//            alternative to a real collapsible section container)
//   callout  the shared block banner (shared/blocks/Callout), so an authored
//            banner is pixel-identical in the studio, the embed and a public
//            page. The `md-blocks` wrapper is what scopes blocks-studio.css.
//
// View mode: read-only prose. Edit mode: ✕ / pencil in the corner + grip;
// the pencil flips the cell into an in-place textarea with a live preview
// beside it, committing on "Salvar" (Escape cancels, Cmd/Ctrl+Enter saves).
import { Check, GripVertical, Hash, Move, Pencil, X } from 'lucide-react';
import { type ReactNode, useEffect, useMemo, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useNavigate } from 'react-router';
import { cn } from '@/lib/cn';
import { Callout } from '@/shared/blocks/Callout';
import type { Fill, FilterValues } from '@/shared/filters/filters';
import { LinkCard } from '@/shared/layout/LinkCard';
import { LiveCard, type LiveShown } from '@/shared/layout/LiveCard';
import { PageCard } from '@/shared/layout/PageCard';
import { PictureCard } from '@/shared/layout/PictureCard';
import { SheetCard } from '@/shared/layout/SheetCard';
import { Markdown } from '@/shared/notes/Markdown';
import { Button } from '@/shared/ui/button';
import { ActionCard } from '@/shared/writes/ActionCard';
import { RecordsCard } from '@/shared/writes/RecordsCard';
import type { Writer } from '@/shared/writes/types';
import { whereOf } from '@/shared/writes/values';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';
import { dashboardsApi } from '../api';
import { askLive } from '../lib/live';
import { isOfStudio, MAX_TEXT_LENGTH, TEXT_TONES } from '../lib/layout';
import { markdownClasses, passageClasses } from '../lib/markdown-classes';
import type { DashboardFilterDef, TextItem, TextTone } from '../types';

const NONE: FilterValues = {};

interface Props {
  item: TextItem;
  editMode: boolean;
  onChange?: (
    id: string,
    patch: Partial<Pick<TextItem, 'text' | 'variant' | 'tone' | 'title'>>,
  ) => void;
  onRemove?: (id: string) => void;
  onArrange?: () => void;
  /** Whether the card can be dragged, which a narrow screen does not let. */
  canDrag?: boolean;
  onLinkEdit?: (item: TextItem) => void;
  /** The page of another system does not make pictures, sheets nor live cards. */
  isInside?: boolean;
  /** Brings the picture of a card. It has to stay the same function. */
  loadPicture?: (picture: string) => Promise<Blob>;
  /** Brings a live card by its id, for who only reads the ones of this dashboard. */
  loadLive?: (item: string, locale: string) => Promise<LiveShown>;
  /** Writes the values of the filters in place of their {{marks}}. */
  fill?: Fill;
  /** The address of a link or a picture, with the values of the filters. */
  url?: string;
  /** The numbers over a picture. */
  over?: ReactNode;
  /** The filters that the author put in this card. */
  filters?: ReactNode;
  /** The filters that a text may show. */
  filterDefs?: DashboardFilterDef[];
  filterValues?: FilterValues;
  /** Writes in the databases, for the cards that do. It has to stay the same object. */
  writer?: Writer;
  /** What a card of code draws. */
  own?: ReactNode;
  /** In a document: the texts are the page, and not notes between the cards. */
  isPassage?: boolean;
  /** Says how to write in an empty text, which who only reads cannot do. */
  isWritten?: boolean;
  /** Opens the numbers of the questions, and gets the mark of the chosen one. */
  onNumber?: (insert: (text: string) => void) => void;
}

export function TextCell({
  item,
  editMode,
  onChange,
  onRemove,
  onArrange,
  canDrag = editMode,
  onLinkEdit,
  isInside = false,
  loadPicture,
  loadLive,
  fill = (text) => text,
  url = item.url,
  over,
  filters,
  filterDefs = [],
  filterValues = NONE,
  writer,
  own,
  isPassage = false,
  isWritten = editMode,
  onNumber,
}: Props) {
  const { t } = useTranslation('dash');
  const navigate = useNavigate();
  const [editing, setEditing] = useState(false);
  const [value, setValue] = useState(item.text);
  const textareaRef = useRef<HTMLTextAreaElement>(null);

  const { limits } = item;
  const where = useMemo(
    () => whereOf(limits, filterDefs, filterValues),
    [limits, filterDefs, filterValues],
  );

  // Leaving edit mode (Done / Discard) must never strand an open editor —
  // derived, not synchronized: there is no state to reset, only a render to
  // not do.
  const isEditing = editing && editMode;

  const open = () => {
    if (
      ['link', 'image', 'page', 'action', 'records', 'sheet', 'live', 'html'].includes(item.variant)
    ) {
      onLinkEdit?.(item);
      return;
    }
    setValue(item.text);
    setEditing(true);
  };

  const commit = () => {
    setEditing(false);
    if (value !== item.text) onChange?.(item.id, { text: value });
  };

  const insert = (mark: string) => {
    const at = textareaRef.current?.selectionStart ?? value.length;
    if (value.length + mark.length > MAX_TEXT_LENGTH) return;
    setValue(value.slice(0, at) + mark + value.slice(at));
    textareaRef.current?.focus();
  };

  const cancel = () => {
    setValue(item.text);
    setEditing(false);
  };

  useEffect(() => {
    if (isEditing) textareaRef.current?.focus();
  }, [isEditing]);

  const empty = item.text.trim() === '';
  const body = empty ? (
    isWritten && <p className="text-sm italic text-muted-foreground">{t('text.emptyHint')}</p>
  ) : (
    <Markdown
      text={item.text}
      fill={fill}
      classes={isPassage ? passageClasses : markdownClasses}
      load={loadPicture}
    />
  );

  const prose = (
    <div
      className={cn(
        'break-words',
        isPassage ? 'space-y-3 text-base leading-7' : 'space-y-2 text-sm',
        isPassage && item.variant === 'heading' && 'text-2xl font-bold tracking-tight',
        !isPassage &&
          item.variant === 'heading' &&
          'flex items-center gap-2.5 space-y-0 pt-2 [&_*]:!m-0 [&_*]:!text-[11px] [&_*]:!font-extrabold [&_*]:uppercase [&_*]:tracking-[0.08em] [&_*]:!text-muted-foreground',
      )}
      data-testid="text-card-body"
    >
      {body}
      {item.variant === 'heading' && !isPassage && (
        <span className="h-px min-w-4 flex-1 bg-border" aria-hidden="true" />
      )}
    </div>
  );

  const writing = {
    ulid: item.write ?? '',
    where,
    closed: item.closed,
    inert: editMode,
  };
  const writes =
    writer && item.variant === 'action' ? (
      <ActionCard
        {...writing}
        writer={writer}
        title={fill(item.title ?? '')}
        text={fill(item.text)}
      />
    ) : writer && item.variant === 'records' ? (
      <RecordsCard {...writing} writer={writer} title={fill(item.title ?? '')} />
    ) : null;

  const callout = (
    <div className="md-blocks h-full" data-testid="text-card-body">
      <Callout
        block={{
          type: 'callout',
          intent: item.tone ?? 'info',
          title: item.title && fill(item.title),
          text: '',
        }}
      >
        <div className="space-y-1.5 break-words">{body}</div>
      </Callout>
    </div>
  );

  const href = `/dashboards/${item.dashboard}`;
  const link = (
    <div className="h-full" inert={editMode || onArrange !== undefined}>
      <LinkCard
        item={{ ...item, url, title: fill(item.title ?? ''), text: fill(item.text) }}
        inside={item.dashboard ? { href, open: () => void navigate(href) } : undefined}
      />
    </div>
  );

  const picture = item.picture && loadPicture && (
    <div className="h-full" inert={editMode || onArrange !== undefined}>
      <PictureCard
        picture={item.picture}
        text={fill(item.text)}
        load={loadPicture}
        url={url}
        inside={item.dashboard ? { href, open: () => void navigate(href) } : undefined}
      >
        {over}
      </PictureCard>
    </div>
  );

  const page = (
    <div className="h-full" inert={editMode || onArrange !== undefined}>
      <PageCard title={fill(item.title ?? '')} url={url} closed={item.closed} />
    </div>
  );

  const sheet = item.block && (
    <div className="cell-block md-blocks h-full" inert={editMode || onArrange !== undefined}>
      <SheetCard title={fill(item.title ?? '')} block={item.block} />
    </div>
  );

  const live = item.live && (
    <div className="cell-block md-blocks h-full" inert={editMode || onArrange !== undefined}>
      <LiveCard
        key={askLive(item.live)}
        title={fill(item.title ?? '')}
        ask={loadLive ? item.id : askLive(item.live)}
        load={loadLive ?? dashboardsApi.live}
      />
    </div>
  );

  if (isEditing) {
    return (
      <div className="wcell-actions flex h-full flex-col gap-2 overflow-hidden rounded-lg border border-primary bg-card p-2 shadow-sm">
        <div className="grid min-h-0 flex-1 gap-2 sm:grid-cols-2">
          <textarea
            ref={textareaRef}
            className="min-h-16 w-full resize-none rounded-md border border-input bg-background p-2 font-mono text-xs focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
            value={value}
            maxLength={MAX_TEXT_LENGTH}
            aria-label={t('text.editorLabel')}
            onChange={(e) => setValue(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === 'Escape') cancel();
              if (e.key === 'Enter' && (e.metaKey || e.ctrlKey)) commit();
            }}
          />
          <div
            className="min-h-0 overflow-auto rounded-md border border-dashed border-border p-2"
            aria-label={t('text.previewLabel')}
          >
            <div className="space-y-2 break-words text-sm">
              <Markdown text={value} fill={fill} classes={markdownClasses} load={loadPicture} />
            </div>
          </div>
        </div>
        <div className="flex shrink-0 flex-wrap items-center gap-2">
          <Select
            value={item.variant}
            onValueChange={(v) => onChange?.(item.id, { variant: v as TextItem['variant'] })}
          >
            <SelectTrigger className="h-7 w-32 text-xs" aria-label={t('text.variantLabel')}>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="text">{t('text.text')}</SelectItem>
              <SelectItem value="heading">{t('text.heading')}</SelectItem>
              <SelectItem value="callout">{t('text.callout')}</SelectItem>
            </SelectContent>
          </Select>

          {item.variant === 'callout' && (
            <Select
              value={item.tone ?? 'info'}
              onValueChange={(v) => onChange?.(item.id, { tone: v as TextTone })}
            >
              <SelectTrigger className="h-7 w-28 text-xs" aria-label={t('text.toneLabel')}>
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {TEXT_TONES.map((tone) => (
                  <SelectItem key={tone} value={tone}>
                    {t(`text.tone.${tone}`)}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          )}

          {filterDefs.length > 0 && (
            <select
              className="h-7 rounded-md border border-input bg-background px-2 text-xs focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
              aria-label={t('text.insertFilter')}
              title={t('text.insertFilterHint')}
              value=""
              onChange={(e) => insert(`{{${e.target.value}}}`)}
            >
              <option value="">{t('text.insertFilter')}</option>
              {filterDefs.map((def) => (
                <option key={def.key} value={def.key}>
                  {def.label}
                </option>
              ))}
            </select>
          )}

          {onNumber && (
            <Button
              variant="outline"
              size="sm"
              className="h-7 text-xs"
              onClick={() => onNumber(insert)}
            >
              <Hash aria-hidden className="h-3 w-3" /> {t('documents:number.action')}
            </Button>
          )}

          <span className="mr-auto text-[10px] text-muted-foreground">
            {t('text.charCount', { count: value.length, max: MAX_TEXT_LENGTH })}
          </span>
          <Button variant="ghost" size="sm" onClick={cancel}>
            {t('common:cancel')}
          </Button>
          <Button size="sm" onClick={commit}>
            <Check className="h-3.5 w-3.5" /> {t('text.save')}
          </Button>
        </div>
      </div>
    );
  }

  // heading and callout bring their OWN chrome (a rule, a banner) — the boxed
  // card frame would draw a second one around it.
  const bare = item.variant !== 'text' || isPassage;

  return (
    <div
      className={cn(
        'group relative flex h-full flex-col overflow-hidden',
        !bare && 'rounded-lg border bg-card shadow-sm',
      )}
    >
      {(editMode || onArrange) && (
        <div className="wcell-actions absolute right-1.5 top-1.5 z-20 flex items-center gap-0.5 rounded-md border bg-card p-0.5 opacity-0 shadow-sm transition-opacity focus-within:opacity-100 group-hover:opacity-100 [@media(hover:none)]:opacity-100">
          {onArrange && (
            <Button
              variant="ghost"
              size="icon"
              className="h-8 w-8"
              aria-label={t('geometry.title')}
              onClick={onArrange}
            >
              <Move aria-hidden className="h-4 w-4" />
            </Button>
          )}
          {editMode && (
            <>
              {!(isInside && isOfStudio(item)) && (
                <button
                  type="button"
                  className="grid h-6 w-6 place-items-center rounded text-muted-foreground hover:bg-secondary hover:text-foreground [@media(hover:none)]:h-11 [@media(hover:none)]:w-11"
                  title={t('text.edit')}
                  aria-label={t('text.edit')}
                  onClick={open}
                >
                  <Pencil className="h-3 w-3" />
                </button>
              )}
              <button
                type="button"
                className="grid h-6 w-6 place-items-center rounded text-muted-foreground hover:bg-secondary hover:text-destructive [@media(hover:none)]:h-11 [@media(hover:none)]:w-11"
                title={t('text.remove')}
                aria-label={t('text.remove')}
                onClick={() => onRemove?.(item.id)}
              >
                <X className="h-3.5 w-3.5" />
              </button>
            </>
          )}
        </div>
      )}

      {(editMode || onArrange) && (
        <div className="flex min-h-9 items-center gap-2 px-3 pe-12 pt-2">
          {canDrag && (
            <GripVertical
              className="h-3.5 w-3.5 shrink-0 cursor-grab text-muted-foreground"
              aria-hidden="true"
            />
          )}
          <span className="truncate text-[10px] uppercase tracking-wide text-muted-foreground">
            {t(`text.${item.variant}`)}
          </span>
        </div>
      )}

      <div
        className={cn(
          'min-h-0 flex-1',
          !isPassage && 'overflow-auto',
          bare ? 'px-1 pb-1' : 'px-3 pb-2',
          !editMode && !bare && 'pt-3',
          !editMode && bare && 'pt-1',
          // Beside the cards that it names, and not beside the ones before.
          item.variant === 'heading' && 'flex flex-col justify-end pb-0',
          !editMode &&
            (writes || ['link', 'image', 'page', 'sheet', 'live', 'html'].includes(item.variant)) &&
            'p-0',
        )}
      >
        {item.variant === 'callout'
          ? callout
          : item.variant === 'link'
            ? link
            : item.variant === 'image'
              ? picture
              : item.variant === 'page'
                ? page
                : item.variant === 'sheet'
                  ? sheet
                  : item.variant === 'live'
                    ? live
                    : item.variant === 'html'
                      ? own
                      : (writes ?? prose)}
      </div>
      {!['link', 'image', 'page'].includes(item.variant) && filters}
    </div>
  );
}
