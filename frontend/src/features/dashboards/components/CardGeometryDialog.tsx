import { useId, useState } from 'react';
import { ArrowDown, ArrowLeft, ArrowRight, ArrowUp } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Button } from '@/shared/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { useEditorStore } from '../editor-store';
import {
  geometryError,
  geometryIsValid,
  geometrySiblings,
  sameGeometry,
  type GeometryError,
} from '../lib/geometry';
import { itemKey } from '../lib/layout';
import type { AnyLayoutItem } from '../types';

/** Edit authored coordinates, never the derived phone/tablet grid. */
export function CardGeometryDialog({
  item,
  onClose,
}: {
  item: AnyLayoutItem;
  onClose: () => void;
}) {
  const { t } = useTranslation('dash');
  const id = useId();
  const [session] = useState(() => useEditorStore.getState().editSession);
  const items = useEditorStore((s) => s.draftLayout);
  const tabs = useEditorStore((s) => s.draftTabs);
  const key = itemKey(item);
  const [fields, setFields] = useState({
    column: String(item.x + 1),
    row: String(item.y + 1),
    width: String(item.w),
    height: String(item.h),
  });
  const here = tabs.find((tab) => tab.id === item.tabId)?.id ?? tabs[0]?.id;
  const [tab, setTab] = useState(here);
  const goesAway = tab !== here;
  const [failure, setFailure] = useState<GeometryError | null>(null);
  const geometry = {
    x: Number(fields.column) - 1,
    y: Number(fields.row) - 1,
    w: Number(fields.width),
    h: Number(fields.height),
  };
  const valid = geometryIsValid(geometry);
  const siblings = geometrySiblings({ tabs, items: items ?? [] }, item);
  const collision =
    valid &&
    !sameGeometry(geometry, item) &&
    geometryError({ tabs, items: items ?? [] }, key, geometry) === 'collision';
  const update = (name: keyof typeof fields, value: string) => {
    setFields((current) => ({ ...current, [name]: value }));
    setFailure(null);
  };
  const preset = (width: number) => {
    setFields((current) => ({
      ...current,
      width: String(width),
      column: String(Math.min(Math.max(1, Number(current.column) || 1), 13 - width)),
    }));
    setFailure(null);
  };
  const end = () => {
    const bottom = siblings
      .filter((other) => itemKey(other) !== key)
      .reduce((max, other) => Math.max(max, other.y + other.h), 0);
    update('row', String(bottom + 1));
  };
  const rows = Math.max(
    8,
    ...siblings.map((other) => other.y + other.h),
    valid ? geometry.y + geometry.h : 0,
  );
  const apply = (event: React.FormEvent) => {
    event.preventDefault();
    if (goesAway) {
      useEditorStore.getState().moveToTab(key, tab!);
      onClose();
      return;
    }
    const error = useEditorStore.getState().updateItemGeometry(key, geometry, { session, item });
    if (error) setFailure(error);
    else onClose();
  };
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
    >
      <DialogContent
        className="max-h-[90dvh] overflow-y-auto sm:max-w-xl"
        onCloseAutoFocus={(event) => {
          const card = [...document.querySelectorAll<HTMLElement>('[data-layout-key]')].find(
            (node) => node.dataset.layoutKey === key,
          );
          if (!card) return;
          event.preventDefault();
          card.focus();
        }}
      >
        <DialogHeader>
          <DialogTitle>{t('geometry.title')}</DialogTitle>
          <DialogDescription>{t('geometry.description')}</DialogDescription>
        </DialogHeader>
        <form onSubmit={apply} noValidate className="flex flex-col gap-4">
          {tabs.length > 1 && (
            <div className="flex flex-col gap-1">
              <Label htmlFor={`${id}-tab`}>{t('geometry.tab')}</Label>
              <select
                id={`${id}-tab`}
                className="h-10 rounded-md border border-input bg-background px-3 text-sm"
                value={tab}
                onChange={(event) => setTab(event.target.value)}
              >
                {tabs.map(({ id: ulid, title }, index) => (
                  <option key={ulid} value={ulid}>
                    {title.trim() || t('tabs.fallback', { index: index + 1 })}
                  </option>
                ))}
              </select>
              {goesAway && <p className="text-xs text-muted-foreground">{t('geometry.tabHint')}</p>}
            </div>
          )}
          <fieldset disabled={goesAway} className="contents">
            <div
              className="flex flex-wrap items-center gap-2"
              role="group"
              aria-label={t('geometry.presets')}
            >
              <Button type="button" variant="outline" size="sm" onClick={() => preset(12)}>
                {t('geometry.full')}
              </Button>
              <Button type="button" variant="outline" size="sm" onClick={() => preset(6)}>
                {t('geometry.half')}
              </Button>
              <Button type="button" variant="outline" size="sm" onClick={() => preset(4)}>
                {t('geometry.third')}
              </Button>
            </div>
            <div className="grid grid-cols-2 gap-3">
              {(['column', 'row', 'width', 'height'] as const).map((name) => (
                <div key={name} className="flex flex-col gap-1">
                  <Label htmlFor={`${id}-${name}`}>{t(`geometry.${name}`)}</Label>
                  <Input
                    id={`${id}-${name}`}
                    type="number"
                    inputMode="numeric"
                    min={1}
                    max={name === 'height' ? 40 : name === 'row' ? undefined : 12}
                    step={1}
                    value={fields[name]}
                    onChange={(event) => update(name, event.target.value)}
                    aria-describedby={`${id}-units`}
                  />
                </div>
              ))}
            </div>
            <p id={`${id}-units`} className="text-xs text-muted-foreground">
              {t('geometry.units')}
            </p>
            <div className="flex flex-wrap gap-2" role="group" aria-label={t('geometry.move')}>
              {(
                [
                  { field: 'column', delta: -1, name: 'left', Icon: ArrowLeft },
                  { field: 'column', delta: 1, name: 'right', Icon: ArrowRight },
                  { field: 'row', delta: -1, name: 'up', Icon: ArrowUp },
                  { field: 'row', delta: 1, name: 'down', Icon: ArrowDown },
                ] as const
              ).map(({ field, delta, name, Icon }) => (
                <Button
                  key={name}
                  type="button"
                  size="icon"
                  variant="outline"
                  disabled={
                    !valid ||
                    Number(fields[field]) + delta < 1 ||
                    (field === 'column' && geometry.x + delta + geometry.w > 12)
                  }
                  aria-label={t(`geometry.${name}`)}
                  onClick={() => update(field, String(Number(fields[field]) + delta))}
                >
                  <Icon aria-hidden className="h-4 w-4" />
                </Button>
              ))}
              <Button type="button" variant="outline" onClick={end}>
                {t('geometry.end')}
              </Button>
            </div>
            <div
              aria-hidden
              className="relative h-36 overflow-hidden rounded-md border border-border bg-muted/30"
            >
              {siblings.map((other) => {
                const selected = itemKey(other) === key;
                const shape = selected && valid ? geometry : other;
                return (
                  <div
                    key={itemKey(other)}
                    className={`absolute rounded-sm border-2 ${selected ? (collision ? 'border-destructive bg-destructive/20' : 'border-primary bg-primary/30') : 'border-border bg-muted'}`}
                    style={{
                      left: `${(shape.x / 12) * 100}%`,
                      top: `${(shape.y / rows) * 100}%`,
                      width: `${(shape.w / 12) * 100}%`,
                      height: `${(shape.h / rows) * 100}%`,
                    }}
                  />
                );
              })}
            </div>
            <p className="text-xs text-muted-foreground">{t('geometry.previewHint')}</p>
            {failure ? (
              <p
                role="alert"
                tabIndex={-1}
                ref={(element) => element?.focus()}
                className="text-sm text-destructive"
              >
                {t(`geometry.errors.${failure}`)}
              </p>
            ) : collision ? (
              <p role="status" className="text-sm text-destructive">
                {t('geometry.errors.collision')}
              </p>
            ) : null}
          </fieldset>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={onClose}>
              {t('common:cancel')}
            </Button>
            <Button type="submit">{t('geometry.apply')}</Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
