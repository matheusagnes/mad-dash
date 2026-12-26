/** In the page of a model of the lake: a table with its rows, which the model can read after. */
import { Table2 } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useNavigate } from 'react-router';
import { useCurrentRole } from '@/features/organizations/queries';
import { Button } from '@/shared/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogForm,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { tableNameOf } from '../lib/state';
import { useConvertModel } from '../queries';
import type { Named } from '../types';
import { useProblem } from './ErrorBox';

export function ConvertButton({ model, engine }: { model: Named; engine: string }) {
  const { t } = useTranslation('transforms');
  const { can } = useCurrentRole();
  const [open, setOpen] = useState(false);
  if (engine !== 'lake' || !can('transforms')) return null;

  return (
    <>
      <Button variant="outline" size="sm" onClick={() => setOpen(true)}>
        <Table2 aria-hidden className="h-4 w-4" />
        {t('convert.button')}
      </Button>
      {open && <ConvertDialog model={model} onClose={() => setOpen(false)} />}
    </>
  );
}

function ConvertDialog({ model, onClose }: { model: Named; onClose: () => void }) {
  const { t } = useTranslation('transforms');
  const { t: tCommon } = useTranslation('common');
  const navigate = useNavigate();
  const problem = useProblem();
  const convert = useConvertModel();
  const [name, setName] = useState(tableNameOf(model.label));

  return (
    <Dialog open onOpenChange={(open) => !open && !convert.isPending && onClose()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{t('convert.title')}</DialogTitle>
          <DialogDescription>{t('convert.hint')}</DialogDescription>
        </DialogHeader>
        <DialogForm
          onSubmit={() => {
            if (name === '' || convert.isPending) return;
            convert.mutate(
              { datasetUlid: model.ulid, name, label: model.label },
              { onSuccess: (made) => void navigate(`/transforms/${made?.ulid ?? ''}`) },
            );
          }}
        >
          <div className="flex flex-col gap-1.5">
            <Label htmlFor="convert-name">{t('name')}</Label>
            <Input
              id="convert-name"
              maxLength={63}
              value={name}
              aria-describedby="convert-name-hint"
              onChange={(event) => setName(event.target.value)}
            />
            <p id="convert-name-hint" className="text-xs text-muted-foreground">
              {t('nameHint')}
            </p>
          </div>
          {convert.isError && (
            <p role="alert" className="text-sm font-medium text-destructive">
              {problem(convert.error)}
            </p>
          )}
          <DialogFooter>
            <Button type="button" variant="outline" onClick={onClose}>
              {tCommon('cancel')}
            </Button>
            <Button type="submit" disabled={name === '' || convert.isPending}>
              {t('create')}
            </Button>
          </DialogFooter>
        </DialogForm>
      </DialogContent>
    </Dialog>
  );
}
