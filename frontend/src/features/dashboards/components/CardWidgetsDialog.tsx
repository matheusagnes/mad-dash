/** The other analyses that are drawn in the same chart of a card. */
import { X } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import type { Source } from '@/shared/layout/sources';
import { Button } from '@/shared/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { useWidgetsOf } from '../queries';
import type { LayoutBinding, LayoutItem } from '../types';
import { WidgetPicker } from './WidgetPicker';

/** As in the server. */
const MOST = 4;

interface Props {
  dashUlid: string;
  item: LayoutItem;
  /** Every widget of the dashboard. */
  used: string[];
  onSave: (others: Array<Source<LayoutBinding>>) => void;
  onClose: () => void;
}

export function CardWidgetsDialog({ dashUlid, item, used, onSave, onClose }: Props) {
  const { t } = useTranslation('dash');
  const [others, setOthers] = useState(item.with ?? []);
  const known = useWidgetsOf([item.widget, ...(item.with ?? []).map(({ widget }) => widget)], true);
  const [picked, setPicked] = useState<Record<string, string>>({});
  const nameOf = (ulid: string) =>
    picked[ulid] ?? known.data?.find((one) => one.ulid === ulid)?.name ?? '…';
  const taken = new Set([...used, ...others.map(({ widget }) => widget)]);

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="max-h-[90vh] overflow-y-auto">
        <DialogHeader>
          <DialogTitle>{t('together.title')}</DialogTitle>
          <DialogDescription>{t('together.description')}</DialogDescription>
        </DialogHeader>
        <ul className="flex flex-col gap-1.5">
          <li className="rounded-md border bg-secondary/40 px-3 py-2 text-sm font-medium">
            {nameOf(item.widget)}
          </li>
          {others.map(({ widget }) => (
            <li
              key={widget}
              className="flex items-center gap-2 rounded-md border px-3 py-1 text-sm"
            >
              <span className="min-w-0 flex-1 truncate">{nameOf(widget)}</span>
              <Button
                variant="ghost"
                size="icon"
                aria-label={t('together.remove', { name: nameOf(widget) })}
                onClick={() => setOthers(others.filter((one) => one.widget !== widget))}
              >
                <X aria-hidden className="h-4 w-4" />
              </Button>
            </li>
          ))}
        </ul>
        <WidgetPicker
          dashUlid={dashUlid}
          label={t('together.add')}
          hint={others.length >= MOST ? t('together.full', { count: MOST }) : t('together.hint')}
          used={taken}
          disabled={others.length >= MOST}
          onPick={({ ulid, name }) => {
            setPicked({ ...picked, [ulid]: name });
            setOthers([...others, { widget: ulid }]);
          }}
        />
        <DialogFooter>
          <Button variant="outline" onClick={onClose}>
            {t('common:cancel')}
          </Button>
          <Button
            onClick={() => {
              onSave(others);
              onClose();
            }}
          >
            {t('common:save')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
