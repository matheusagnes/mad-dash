/** In the builder: the code that draws the rows of a table in place of the table. */
import { useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useBuilderStore } from '@/features/widgets/builder-store';
import type { Block } from '@/shared/blocks/types';
import { ownData } from '@/shared/own/data';
import { Button } from '@/shared/ui/button';
import { TABLE_EXAMPLE } from './examples';
import { OwnCodeDialog } from './OwnCodeDialog';
import { OwnCodeSign } from './OwnCodeSign';

export function OwnCodeFields({ block }: { block?: Block }) {
  const { t } = useTranslation('owncode');
  const patchStyle = useBuilderStore((s) => s.patchStyle);
  const code = useBuilderStore((s) => s.draft.display.style.html) ?? '';
  const [open, setOpen] = useState(false);
  const state = useMemo(() => ownData(block) ?? { columns: [], rows: [] }, [block]);

  return (
    <div className="flex flex-col gap-2">
      <span className="text-sm font-medium">{t('table.title')}</span>
      <p className="text-xs text-muted-foreground">{t('table.hint')}</p>
      {code !== '' && <OwnCodeSign code={code} />}
      <div className="flex flex-wrap gap-2">
        <Button type="button" variant="outline" size="sm" onClick={() => setOpen(true)}>
          {t(code === '' ? 'table.write' : 'table.change')}
        </Button>
        {code !== '' && (
          <Button
            type="button"
            variant="ghost"
            size="sm"
            onClick={() => patchStyle({ html: undefined })}
          >
            {t('table.remove')}
          </Button>
        )}
      </div>
      {open && (
        <OwnCodeDialog
          title={t('table.title')}
          code={code}
          example={TABLE_EXAMPLE}
          state={state}
          onSave={(html) => patchStyle({ html })}
          onClose={() => setOpen(false)}
        />
      )}
    </div>
  );
}
