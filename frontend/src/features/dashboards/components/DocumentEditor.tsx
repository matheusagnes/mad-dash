/** A document while somebody writes it: its texts and cards one under the other. */
import {
  ArrowDown,
  ArrowUp,
  ChartColumn,
  FoldVertical,
  Image as ImageIcon,
  Link as LinkIcon,
  MessageSquareWarning,
  Pencil,
  Plus,
  Trash2,
  Type,
  UnfoldVertical,
} from 'lucide-react';
import { type CSSProperties, Fragment, type ReactNode, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useCurrentOrganization } from '@/features/settings/queries';
import { fillAddress, fillWith } from '@/shared/filters/filters';
import { rowsToPx } from '@/shared/layout/responsive';
import type { LiveShown } from '@/shared/layout/LiveCard';
import '@/shared/layout/static-grid.css';
import { figureParams } from '@/shared/notes/figures';
import { todayIn } from '@/shared/period/period';
import { Button } from '@/shared/ui/button';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/shared/ui/dropdown-menu';
import { useEditorStore } from '../editor-store';
import { isOfStudio, isTextItem, itemKey, MAX_ROWS } from '../lib/layout';
import { useFigures } from '../queries';
import type {
  AnyLayoutItem,
  DashboardFilterDef,
  LayoutDoc,
  LayoutSource,
  TextItem,
} from '../types';
import { CardFilterControls } from './CardFilterControls';
import { NumberDialog } from './NumberDialog';
import { PassageEditor } from './PassageEditor';
import { TextCell } from './TextCell';
import { WidgetCell } from './WidgetCell';

interface Props {
  dashUlid: string;
  doc: LayoutDoc;
  /** What the server has, which is where the numbers come from. */
  savedLayout: LayoutSource;
  filterDefs: DashboardFilterDef[];
  loadPicture: (picture: string) => Promise<Blob>;
  loadLive?: (item: string, locale: string) => Promise<LiveShown>;
  isInside: boolean;
  onAddWidget: () => void;
  onAddLink: () => void;
  onAddPicture: () => void;
  /** Opens the dialog of a link or of a picture. */
  onLinkEdit: (item: TextItem) => void;
}

export function DocumentEditor({
  dashUlid,
  doc,
  savedLayout,
  filterDefs,
  loadPicture,
  loadLive,
  isInside,
  onAddWidget,
  onAddLink,
  onAddPicture,
  onLinkEdit,
}: Props) {
  const { t, i18n } = useTranslation('documents');
  const zone = useCurrentOrganization().data?.timezone;
  const values = useEditorStore((s) => s.filterValues);
  const { addTextItem, updateTextItem, removeTextItem, removeWidget } = useEditorStore.getState();
  const { setInsertAfter, moveItem, growItem } = useEditorStore.getState();
  const [writing, setWriting] = useState<string | null>(null);
  const [numberFor, setNumberFor] = useState<((text: string) => void) | null>(null);
  const asked = figureParams(filterDefs, values, i18n.language);
  const figures = useFigures(dashUlid, savedLayout, 'draft', asked);
  const fill = fillWith(filterDefs, values, i18n, todayIn(zone), figures);

  /** The new text opens where it goes, for somebody to write it at once. */
  const addText = (variant: 'text' | 'callout') => {
    addTextItem(variant, '');
    const { draftLayout, insertAfter } = useEditorStore.getState();
    setWriting(insertAfter ?? itemKey(draftLayout!.at(-1)!));
  };
  const add = (after: string | null, isAlways = false) => (
    <AddMenu
      isAlways={isAlways}
      onOpen={() => setInsertAfter(after)}
      items={[
        { name: 'text', icon: <Type />, writes: true, run: () => addText('text') },
        { name: 'analysis', icon: <ChartColumn />, run: onAddWidget },
        {
          name: 'callout',
          icon: <MessageSquareWarning />,
          writes: true,
          run: () => addText('callout'),
        },
        ...(isInside ? [] : [{ name: 'image', icon: <ImageIcon />, run: onAddPicture }]),
        { name: 'link', icon: <LinkIcon />, run: onAddLink },
      ]}
    />
  );

  const edit = (item: TextItem) => {
    if (item.variant === 'link' || item.variant === 'image') onLinkEdit(item);
    else setWriting(itemKey(item));
  };

  const draw = (item: AnyLayoutItem) => {
    if (!isTextItem(item)) {
      return (
        <WidgetCell
          item={item}
          dashUlid={dashUlid}
          filterDefs={filterDefs}
          editMode
          onRemove={removeWidget}
        />
      );
    }
    if (writing === itemKey(item)) {
      return (
        <PassageEditor
          item={item}
          filterDefs={filterDefs}
          onChange={(patch) => updateTextItem(item.id, patch)}
          onNumber={(insert) => setNumberFor(() => insert)}
          onDone={() => setWriting(null)}
        />
      );
    }
    return (
      <TextCell
        item={item}
        editMode={false}
        isPassage
        isWritten
        loadPicture={loadPicture}
        loadLive={loadLive}
        fill={fill}
        url={item.url && fillAddress(item.url, filterDefs, values)}
        filters={<CardFilterControls dashUlid={dashUlid} defs={filterDefs} at={item.id} />}
      />
    );
  };

  return (
    <div className="md-look" data-testid="document-editor">
      {numberFor && (
        <NumberDialog
          dashUlid={dashUlid}
          filterDefs={filterDefs}
          onInsert={numberFor}
          onClose={() => setNumberFor(null)}
        />
      )}
      <div className="document">
        {doc.items.length === 0 && (
          <p className="pb-2 pt-10 text-center text-muted-foreground">{t('empty')}</p>
        )}
        {doc.items.length > 0 && add(null)}
        {doc.items.map((item, i) => {
          const key = itemKey(item);
          const isLast = i === doc.items.length - 1;
          const isCard = !isTextItem(item);
          const mayWrite = !isCard && !(isInside && isOfStudio(item));
          const hasHeight = isCard || item.variant === 'image' || item.variant === 'link';
          return (
            <Fragment key={key}>
              <section
                className="group/part relative"
                aria-label={t('part', { at: i + 1, of: doc.items.length })}
              >
                <div
                  className={hasHeight ? 'phone-cell' : undefined}
                  style={{ '--phone-tall': `${rowsToPx(item.h)}px` } as CSSProperties}
                  onDoubleClick={mayWrite ? () => edit(item) : undefined}
                >
                  {draw(item)}
                </div>
                <div className="flex justify-end gap-0.5 pt-1 opacity-0 transition-opacity focus-within:opacity-100 group-hover/part:opacity-100 [@media(hover:none)]:opacity-100">
                  {mayWrite && writing !== key && (
                    <Action
                      label={t('actions.edit')}
                      icon={<Pencil />}
                      onClick={() => edit(item)}
                    />
                  )}
                  {hasHeight && (
                    <>
                      <Action
                        label={t('actions.shorter')}
                        icon={<FoldVertical />}
                        disabled={item.h <= 1}
                        onClick={() => growItem(key, -1)}
                      />
                      <Action
                        label={t('actions.taller')}
                        icon={<UnfoldVertical />}
                        disabled={item.h >= MAX_ROWS}
                        onClick={() => growItem(key, 1)}
                      />
                    </>
                  )}
                  <Action
                    label={t('actions.up')}
                    icon={<ArrowUp />}
                    disabled={i === 0}
                    onClick={() => moveItem(key, -1)}
                  />
                  <Action
                    label={t('actions.down')}
                    icon={<ArrowDown />}
                    disabled={isLast}
                    onClick={() => moveItem(key, 1)}
                  />
                  <Action
                    label={t('actions.remove')}
                    icon={<Trash2 />}
                    onClick={() => (isCard ? removeWidget(item.widget) : removeTextItem(item.id))}
                  />
                </div>
              </section>
              {!isLast && add(key)}
            </Fragment>
          );
        })}
        {add(doc.items.length > 0 ? itemKey(doc.items.at(-1)!) : null, true)}
      </div>
    </div>
  );
}

function Action({
  label,
  icon,
  disabled,
  onClick,
}: {
  label: string;
  icon: ReactNode;
  disabled?: boolean;
  onClick: () => void;
}) {
  return (
    <Button
      variant="ghost"
      size="icon"
      className="h-8 w-8 text-muted-foreground [&_svg]:h-4 [&_svg]:w-4"
      title={label}
      aria-label={label}
      disabled={disabled}
      onClick={onClick}
    >
      {icon}
    </Button>
  );
}

function AddMenu({
  isAlways,
  onOpen,
  items,
}: {
  /** At the end of the document. Between two parts it waits for the pointer or the focus. */
  isAlways: boolean;
  onOpen: () => void;
  /** What writes begins when the menu is gone, which would take the focus back from the text. */
  items: Array<{ name: string; icon: ReactNode; writes?: boolean; run: () => void }>;
}) {
  const { t } = useTranslation('documents');
  const chosen = useRef<(() => void) | null>(null);
  return (
    <DropdownMenu onOpenChange={(open) => open && onOpen()}>
      <DropdownMenuTrigger asChild>
        {isAlways ? (
          <Button variant="outline" className="mt-4 w-full border-dashed">
            <Plus aria-hidden className="h-4 w-4" /> {t('add.label')}
          </Button>
        ) : (
          <button
            type="button"
            aria-label={t('add.here')}
            title={t('add.here')}
            className="flex h-6 w-full items-center gap-2 text-muted-foreground opacity-0 transition-opacity before:h-px before:flex-1 before:bg-border after:h-px after:flex-1 after:bg-border hover:opacity-100 focus-visible:opacity-100 data-[state=open]:opacity-100 [@media(hover:none)]:opacity-100"
          >
            <Plus aria-hidden className="h-4 w-4" />
          </button>
        )}
      </DropdownMenuTrigger>
      <DropdownMenuContent
        onCloseAutoFocus={(event) => {
          if (!chosen.current) return;
          event.preventDefault();
          chosen.current();
          chosen.current = null;
        }}
      >
        {items.map(({ name, icon, writes, run }) => (
          <DropdownMenuItem
            key={name}
            className="[&_svg]:h-4 [&_svg]:w-4"
            onSelect={writes ? () => (chosen.current = run) : run}
          >
            {icon} {t(`add.${name}`)}
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
