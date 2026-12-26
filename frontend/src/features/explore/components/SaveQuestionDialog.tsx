/**
 * "Salvar como widget" — the moment a question stops being a question.
 *
 * One dialog, one round of decisions: a name, and optionally the dashboard it
 * should land on. Everything else (kind, spec, dataset) is already decided by
 * what is on screen.
 *
 * A TABLE question additionally promotes its ad-hoc model into a real one
 * first — the dialog says so rather than doing it behind the user's back.
 */
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useNavigate } from 'react-router';
import { toast } from 'sonner';
import { useCreateDataset } from '@/features/datasets/queries';
import { dashboardsApi } from '@/features/dashboards/api';
import { useDashboardList } from '@/features/dashboards/queries';
import { appendWidget, normalizeDoc } from '@/features/dashboards/lib/layout';
import { useCreateWidget } from '@/features/widgets/queries';
import { errorText } from '@/lib/error-text';
import { ApiError } from '@/lib/http';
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
import { useExploreSchema } from '../queries';
import { adhocDefinition, widgetPayloadFor } from '../lib/save';
import type { ExploreQuestion } from '../types';

const NO_DASHBOARD = '__none__';

export function SaveQuestionDialog({
  open,
  onOpenChange,
  question,
  defaultName,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  question: ExploreQuestion;
  defaultName: string;
}) {
  const { t } = useTranslation('explore');
  const navigate = useNavigate();
  const [name, setName] = useState(defaultName);
  const [dashboard, setDashboard] = useState(NO_DASHBOARD);
  const [saving, setSaving] = useState(false);

  const dashboards = useDashboardList('');
  const createWidget = useCreateWidget();
  const createDataset = useCreateDataset();
  const schema = useExploreSchema(
    question.source.kind === 'table' ? question.source.dataSourceUlid : null,
  );

  const promoting = question.source.kind === 'table';

  const save = async () => {
    setSaving(true);
    try {
      let datasetUlid = question.source.datasetUlid;

      if (promoting) {
        const table = schema.data?.schema.tables.find(
          (entry) => entry.name === question.source.table,
        );
        if (!table || question.source.dataSourceUlid === null) {
          throw new ApiError(0, 'explore.table_unavailable', t('save.tableUnavailable'));
        }
        const created = await createDataset.mutateAsync({
          name: table.name,
          dataSourceUlid: question.source.dataSourceUlid,
          definition: adhocDefinition(table),
        });
        datasetUlid = created.ulid;
      }

      if (datasetUlid === null) throw new ApiError(0, 'explore.no_dataset', t('save.noDataset'));

      const widget = await createWidget.mutateAsync(
        widgetPayloadFor(question, name.trim() || defaultName, datasetUlid),
      );

      if (dashboard !== NO_DASHBOARD) {
        const doc = await dashboardsApi.get(dashboard, 'draft');
        const layout = normalizeDoc(doc.layout);
        await dashboardsApi.update(dashboard, {
          layout: { tabs: layout.tabs, items: appendWidget(layout, widget.ulid) },
        });
      }

      toast.success(t('save.saved'));
      onOpenChange(false);
      await navigate(`/widgets/${widget.ulid}/edit`);
    } catch (error) {
      toast.error(errorText(error, t('save.failed')));
    } finally {
      setSaving(false);
    }
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{t('save.title')}</DialogTitle>
          <DialogDescription>
            {promoting
              ? t('save.promoteHint', { table: question.source.table ?? '' })
              : t('save.hint')}
          </DialogDescription>
        </DialogHeader>

        <div className="flex flex-col gap-4">
          <div className="flex flex-col gap-1.5">
            <Label htmlFor="explore-save-name">{t('save.name')}</Label>
            <Input
              id="explore-save-name"
              value={name}
              onChange={(e) => setName(e.target.value)}
              placeholder={defaultName}
            />
          </div>

          <div className="flex flex-col gap-1.5">
            <Label>{t('save.dashboard')}</Label>
            <Select value={dashboard} onValueChange={setDashboard}>
              <SelectTrigger aria-label={t('save.dashboard')}>
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value={NO_DASHBOARD}>{t('save.noDashboard')}</SelectItem>
                {(dashboards.data?.items ?? []).map((item) => (
                  <SelectItem key={item.ulid} value={item.ulid}>
                    {item.name}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
        </div>

        <DialogFooter>
          <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
            {t('save.cancel')}
          </Button>
          <Button type="button" onClick={() => void save()} disabled={saving}>
            {saving ? t('save.saving') : t('save.action')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
