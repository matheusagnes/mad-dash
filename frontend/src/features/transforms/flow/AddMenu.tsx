import { Plus } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Button } from '@/shared/ui/button';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/shared/ui/dropdown-menu';
import { ICONS } from './describe';
import { STEPS, type StepKind } from './flow';

export function AddMenu({ block, onAdd }: { block: string; onAdd: (kind: StepKind) => void }) {
  const { t } = useTranslation('transforms');
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button size="sm" variant="ghost" aria-label={t('flow.addAfter', { block })}>
          <Plus aria-hidden className="mr-1 h-3.5 w-3.5" />
          {t('flow.addShort')}
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="start">
        {STEPS.map((kind) => {
          const Icon = ICONS[kind];
          return (
            <DropdownMenuItem key={kind} onSelect={() => onAdd(kind)}>
              <Icon aria-hidden className="mr-2 h-4 w-4" />
              {t(`flow.kinds.${kind}`)}
            </DropdownMenuItem>
          );
        })}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
