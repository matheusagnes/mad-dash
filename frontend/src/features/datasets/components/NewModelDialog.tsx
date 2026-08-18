/**
 * "Novo modelo" mode chooser — the base mode is a creation-time decision
 * (locked afterwards, see model-store), so the two paths are presented as
 * explicit cards before the builder opens: Visual (tables/joins) vs
 * Avançado (SQL, routed with ?mode=sql).
 */
import { Code, Table } from 'lucide-react';
import { useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from '@/shared/ui/dialog';

export function NewModelDialog({ trigger }: { trigger: ReactNode }) {
  const { t } = useTranslation('models');
  const [open, setOpen] = useState(false);

  const cardClass =
    'flex flex-col items-start gap-2 rounded-lg border border-border p-4 text-left transition-colors hover:border-primary hover:bg-accent';

  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogTrigger asChild>{trigger}</DialogTrigger>
      <DialogContent className="sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>{t('modeChooser.title')}</DialogTitle>
          <DialogDescription>{t('modeChooser.description')}</DialogDescription>
        </DialogHeader>
        <div className="grid gap-3 sm:grid-cols-2">
          <Link to="/models/new" className={cardClass} onClick={() => setOpen(false)}>
            <Table aria-hidden className="h-5 w-5 text-muted-foreground" />
            <span className="text-sm font-medium text-foreground">
              {t('modeChooser.visualTitle')}
            </span>
            <span className="text-xs text-muted-foreground">
              {t('modeChooser.visualDescription')}
            </span>
          </Link>
          <Link to="/models/new?mode=sql" className={cardClass} onClick={() => setOpen(false)}>
            <Code aria-hidden className="h-5 w-5 text-muted-foreground" />
            <span className="text-sm font-medium text-foreground">
              {t('modeChooser.sqlTitle')}
            </span>
            <span className="text-xs text-muted-foreground">{t('modeChooser.sqlDescription')}</span>
          </Link>
        </div>
      </DialogContent>
    </Dialog>
  );
}
