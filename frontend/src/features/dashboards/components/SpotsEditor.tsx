/** Which numbers go over a picture, and where. */
import { X } from 'lucide-react';
import { type MouseEvent, useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { PictureCard } from '@/shared/layout/PictureCard';
import type { Spot } from '@/shared/layout/sources';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { useWidgetsOf } from '../queries';
import type { LayoutBinding } from '../types';
import { WidgetPicker } from './WidgetPicker';

/** As in the server. */
const MOST = 24;
const MAX_LABEL = 60;
const SELECT =
  'h-9 w-full rounded-md border border-input bg-background px-2 text-sm focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring';

type Placed = Spot<LayoutBinding>;

interface Props {
  dashUlid: string;
  picture: string;
  text: string;
  load: (picture: string) => Promise<Blob>;
  spots: Placed[];
  used: string[];
  onChange: (spots: Placed[]) => void;
}

const within = (value: number) => Math.min(100, Math.max(0, Math.round(value * 10) / 10));

export function SpotsEditor({ dashUlid, picture, text, load, spots, used, onChange }: Props) {
  const { t } = useTranslation('dash');
  const id = useId();
  const [chosen, setChosen] = useState<string | null>(spots[0]?.widget ?? null);
  const [picked, setPicked] = useState<Record<string, string>>({});
  const known = useWidgetsOf(
    spots.map(({ widget }) => widget),
    true,
  );
  const nameOf = (ulid: string) =>
    picked[ulid] ?? known.data?.find((one) => one.ulid === ulid)?.name ?? '…';
  const spot = spots.find(({ widget }) => widget === chosen);
  const change = (patch: Partial<Placed>) =>
    onChange(spots.map((one) => (one.widget === chosen ? { ...one, ...patch } : one)));
  const place = (event: MouseEvent<HTMLElement>) => {
    if (!spot) return;
    const box = event.currentTarget.getBoundingClientRect();
    change({
      x: within(((event.clientX - box.left) / box.width) * 100),
      y: within(((event.clientY - box.top) / box.height) * 100),
    });
  };

  return (
    <div className="flex flex-col gap-3">
      <div className="h-56 rounded-md border bg-secondary/30 p-1">
        <PictureCard picture={picture} text={text} load={load}>
          {/* For a pointer: the fields below do the same for a keyboard. */}
          <div className="absolute inset-0 cursor-crosshair" aria-hidden="true" onClick={place} />
          {spots.map((one) => (
            <button
              key={one.widget}
              type="button"
              aria-pressed={one.widget === chosen}
              className={[
                'picc-spot',
                one.size && `picc-spot-${one.size}`,
                one.tone && `picc-spot-${one.tone}`,
                one.widget === chosen && 'outline outline-2 outline-ring',
              ]
                .filter(Boolean)
                .join(' ')}
              style={{ left: `${one.x}%`, top: `${one.y}%` }}
              onClick={() => setChosen(one.widget)}
            >
              {one.label || nameOf(one.widget)}
            </button>
          ))}
        </PictureCard>
      </div>
      {spot && (
        <div
          className="grid grid-cols-2 gap-3 rounded-md border p-3"
          role="group"
          aria-label={nameOf(spot.widget)}
        >
          <p className="col-span-2 flex items-center gap-2 text-sm font-medium">
            <span className="min-w-0 flex-1 truncate">{nameOf(spot.widget)}</span>
            <Button
              type="button"
              variant="ghost"
              size="icon"
              aria-label={t('spots.remove', { name: nameOf(spot.widget) })}
              onClick={() => {
                const left = spots.filter(({ widget }) => widget !== spot.widget);
                onChange(left);
                setChosen(left[0]?.widget ?? null);
              }}
            >
              <X aria-hidden className="h-4 w-4" />
            </Button>
          </p>
          <div className="col-span-2 flex flex-col gap-1.5">
            <Label htmlFor={`${id}-label`}>{t('spots.label')}</Label>
            <Input
              id={`${id}-label`}
              value={spot.label ?? ''}
              maxLength={MAX_LABEL}
              onChange={(event) => change({ label: event.target.value || undefined })}
            />
          </div>
          {(['x', 'y'] as const).map((axis) => (
            <div key={axis} className="flex flex-col gap-1.5">
              <Label htmlFor={`${id}-${axis}`}>{t(`spots.${axis}`)}</Label>
              <Input
                id={`${id}-${axis}`}
                type="number"
                min={0}
                max={100}
                step={1}
                value={spot[axis]}
                onChange={(event) => change({ [axis]: within(Number(event.target.value)) })}
              />
            </div>
          ))}
          <div className="flex flex-col gap-1.5">
            <Label htmlFor={`${id}-size`}>{t('spots.size')}</Label>
            <select
              id={`${id}-size`}
              className={SELECT}
              value={spot.size ?? ''}
              onChange={(event) =>
                change({ size: (event.target.value || undefined) as Placed['size'] })
              }
            >
              <option value="small">{t('spots.small')}</option>
              <option value="">{t('spots.medium')}</option>
              <option value="large">{t('spots.large')}</option>
            </select>
          </div>
          <div className="flex flex-col gap-1.5">
            <Label htmlFor={`${id}-tone`}>{t('spots.tone')}</Label>
            <select
              id={`${id}-tone`}
              className={SELECT}
              value={spot.tone ?? ''}
              onChange={(event) =>
                change({ tone: (event.target.value || undefined) as Placed['tone'] })
              }
            >
              <option value="">{t('spots.light')}</option>
              <option value="dark">{t('spots.dark')}</option>
              <option value="accent">{t('spots.accent')}</option>
            </select>
          </div>
        </div>
      )}
      <WidgetPicker
        dashUlid={dashUlid}
        label={t('spots.add')}
        hint={t('spots.hint')}
        used={new Set([...used, ...spots.map(({ widget }) => widget)])}
        disabled={spots.length >= MOST}
        onPick={({ ulid, name }) => {
          setPicked({ ...picked, [ulid]: name });
          onChange([...spots, { widget: ulid, x: 50, y: 50 }]);
          setChosen(ulid);
        }}
      />
    </div>
  );
}
