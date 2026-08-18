/**
 * Per-dashboard toggle: WHICH timelines annotate this dashboard's charts.
 *
 * Renders NOTHING when the organization has no timeline yet. That is the whole
 * discipline of this feature — a fresh install must not grow an empty
 * "Timelines" control next to every dashboard title for a thing nobody uses.
 * Once one timeline exists the button appears, and its default state is "all
 * of them", so a dashboard still needs no setup.
 *
 * The selection is a LIVE dashboard setting (like the refresh interval), not
 * part of the published snapshot: ticking a timeline on must never make a
 * published dashboard look changed.
 */
import { CalendarClock } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { useDashboard, useUpdateDashboard } from '@/features/dashboards/queries';
import { Button } from '@/shared/ui/button';
import { Checkbox } from '@/shared/ui/checkbox';
import { Popover, PopoverContent, PopoverTrigger } from '@/shared/ui/popover';
import { TimelineGlyph } from './TimelineGlyph';
import { useTimelines } from '../queries';

export function DashboardTimelinesButton({ ulid }: { ulid: string }) {
  const { t } = useTranslation('timelines');
  const timelines = useTimelines({});
  const dashboard = useDashboard(ulid);
  const update = useUpdateDashboard(ulid);

  const all = timelines.data?.items ?? [];
  // Only the timelines that could possibly apply here: organization-wide ones
  // and the ones attached to THIS dashboard. A timeline pinned to another
  // dashboard is not a choice this screen has.
  const applicable = all.filter(
    (timeline) => timeline.scope === 'org' || timeline.dashboard?.ulid === ulid,
  );

  if (applicable.length === 0) return null;

  const selected = dashboard.data?.timelines ?? null;
  const isOn = (candidate: string) => selected === null || selected.includes(candidate);

  const toggle = (candidate: string) => {
    // null ("all") materializes into an explicit list the moment the user
    // deselects something — otherwise there would be nothing to remove from.
    const current = selected ?? applicable.map((timeline) => timeline.ulid);
    const next = current.includes(candidate)
      ? current.filter((one) => one !== candidate)
      : [...current, candidate];

    update.mutate({
      // Back to the default when everything is on again: a dashboard that
      // shows all of them should keep picking up new timelines automatically.
      timelines: next.length === applicable.length ? null : next,
    });
  };

  return (
    <Popover>
      <PopoverTrigger asChild>
        <Button variant="outline" aria-label={t('dashboard.button')} title={t('dashboard.button')}>
          <CalendarClock className="h-4 w-4" />
          <span className="hidden sm:inline">{t('dashboard.button')}</span>
        </Button>
      </PopoverTrigger>
      <PopoverContent align="end" className="w-64">
        <p className="mb-2 text-xs text-muted-foreground">{t('dashboard.hint')}</p>
        <ul className="flex flex-col gap-1.5">
          {applicable.map((timeline) => (
            <li key={timeline.ulid}>
              <label className="flex cursor-pointer items-center gap-2 text-sm">
                <Checkbox
                  checked={isOn(timeline.ulid)}
                  onCheckedChange={() => toggle(timeline.ulid)}
                />
                <TimelineGlyph
                  icon={timeline.icon}
                  color={timeline.color}
                  className="h-3.5 w-3.5 shrink-0"
                />
                <span className="truncate">{timeline.name}</span>
              </label>
            </li>
          ))}
        </ul>
      </PopoverContent>
    </Popover>
  );
}
