/**
 * Create / edit one timeline.
 *
 * Four fields and two pickers, because a timeline is a LABEL — the work is in
 * its events. The scope picker is the only thing that needs explaining, so it
 * carries a one-line hint instead of a help icon nobody opens.
 */
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useDashboardList } from '@/features/dashboards/queries';
import { cn } from '@/lib/cn';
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
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';
import { TimelineGlyph } from './TimelineGlyph';
import { TIMELINE_COLORS, TIMELINE_ICONS, type Timeline, type TimelinePayload } from '../types';

/** The scope select's "no scope" option — a value, because Radix needs one. */
const ORG = '__org__';

export function TimelineFormDialog({
  open,
  timeline,
  pending,
  onOpenChange,
  onSubmit,
}: {
  open: boolean;
  /** Absent → create. */
  timeline?: Timeline;
  pending: boolean;
  onOpenChange: (open: boolean) => void;
  onSubmit: (payload: TimelinePayload) => void;
}) {
  const { t } = useTranslation('timelines');

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>{timeline ? t('form.editTitle') : t('form.createTitle')}</DialogTitle>
          <DialogDescription>{t('form.description')}</DialogDescription>
        </DialogHeader>
        {/* The form is its OWN component, mounted only while the dialog is
            open: reopening it is a fresh mount, so the fields seed themselves
            from `timeline` instead of being reset inside an effect. */}
        {open && (
          <Form
            timeline={timeline}
            pending={pending}
            onCancel={() => onOpenChange(false)}
            onSubmit={onSubmit}
          />
        )}
      </DialogContent>
    </Dialog>
  );
}

function Form({
  timeline,
  pending,
  onCancel,
  onSubmit,
}: {
  timeline?: Timeline;
  pending: boolean;
  onCancel: () => void;
  onSubmit: (payload: TimelinePayload) => void;
}) {
  const { t } = useTranslation('timelines');
  const [name, setName] = useState(timeline?.name ?? '');
  const [description, setDescription] = useState(timeline?.description ?? '');
  const [icon, setIcon] = useState<string>(timeline?.icon ?? TIMELINE_ICONS[0]);
  const [color, setColor] = useState<string>(timeline?.color ?? TIMELINE_COLORS[0]);
  const [dashboard, setDashboard] = useState<string>(timeline?.dashboard?.ulid ?? ORG);

  // The dashboard picker is only loaded while the dialog is open — the list
  // is irrelevant to every other screen this component sits behind.
  const dashboards = useDashboardList('', '', {});

  const submit = () => {
    if (name.trim() === '') return;
    onSubmit({
      name: name.trim(),
      description: description.trim() === '' ? null : description.trim(),
      icon,
      color,
      dashboard: dashboard === ORG ? null : dashboard,
    });
  };

  return (
    <>
      <div className="flex flex-col gap-4">
          <div className="flex flex-col gap-1.5">
            <Label htmlFor="tl-name">{t('form.name')}</Label>
            <Input
              id="tl-name"
              value={name}
              autoFocus
              placeholder={t('form.namePlaceholder')}
              onChange={(e) => setName(e.target.value)}
              onKeyDown={(e) => e.key === 'Enter' && submit()}
            />
          </div>

          <div className="flex flex-col gap-1.5">
            <Label htmlFor="tl-desc">{t('form.descriptionField')}</Label>
            <Input
              id="tl-desc"
              value={description}
              placeholder={t('form.descriptionPlaceholder')}
              onChange={(e) => setDescription(e.target.value)}
            />
          </div>

          <div className="flex flex-col gap-1.5">
            <Label>{t('form.look')}</Label>
            <div className="flex flex-wrap gap-1">
              {TIMELINE_ICONS.map((name_) => (
                <button
                  key={name_}
                  type="button"
                  aria-label={t(`icons.${name_}`)}
                  aria-pressed={icon === name_}
                  className={cn(
                    'grid h-8 w-8 place-items-center rounded border text-muted-foreground hover:bg-secondary',
                    icon === name_ && 'border-primary bg-secondary text-foreground',
                  )}
                  onClick={() => setIcon(name_)}
                >
                  <TimelineGlyph icon={name_} className="h-4 w-4" />
                </button>
              ))}
            </div>
            <div className="mt-1 flex flex-wrap gap-1">
              {TIMELINE_COLORS.map((token) => (
                <button
                  key={token}
                  type="button"
                  aria-label={token}
                  aria-pressed={color === token}
                  className={cn(
                    'h-6 w-6 rounded-full border-2',
                    color === token ? 'border-foreground' : 'border-transparent',
                  )}
                  style={{ background: token }}
                  onClick={() => setColor(token)}
                />
              ))}
            </div>
          </div>

          <div className="flex flex-col gap-1.5">
            <Label htmlFor="tl-scope">{t('form.scope')}</Label>
            <Select value={dashboard} onValueChange={setDashboard}>
              <SelectTrigger id="tl-scope">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value={ORG}>{t('form.scopeOrg')}</SelectItem>
                {(dashboards.data?.items ?? []).map((d) => (
                  <SelectItem key={d.ulid} value={d.ulid}>
                    {d.name}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
            <p className="text-xs text-muted-foreground">{t('form.scopeHint')}</p>
          </div>
        </div>

      <DialogFooter>
        <Button variant="outline" onClick={onCancel}>
          {t('common:cancel')}
        </Button>
        <Button disabled={pending || name.trim() === ''} onClick={submit}>
          {timeline ? t('form.save') : t('form.create')}
        </Button>
      </DialogFooter>
    </>
  );
}
