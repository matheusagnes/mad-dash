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
import { useCreateWidget, useUpdateWidget, useWidget } from '@/features/widgets/queries';
import type { Widget, WidgetSpec } from '@/features/widgets/types';
import { cn } from '@/lib/cn';
import { ApiError, errorKey } from '@/lib/http';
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
import { Switch } from '@/shared/ui/switch';
import { useExploreSchema } from '../queries';
import { questionKind, replacingSpec } from '../lib/question-spec';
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
  const { t: tErrors } = useTranslation('errors');
  const navigate = useNavigate();
  const [name, setName] = useState(defaultName);
  const [dashboard, setDashboard] = useState(NO_DASHBOARD);
  const [onlyThere, setOnlyThere] = useState(false);
  const [saving, setSaving] = useState(false);

  const dashboards = useDashboardList('');
  const createWidget = useCreateWidget();
  const createDataset = useCreateDataset();
  const schema = useExploreSchema(
    question.source.kind === 'table' ? question.source.dataSourceUlid : null,
  );

  const promoting = question.source.kind === 'table';
  const original = useWidget(question.widget).data;
  const replaceable =
    original?.spec && original.kind === questionKind(question) ? original : undefined;
  const [replacing, setReplacing] = useState(true);
  const updateWidget = useUpdateWidget(question.widget ?? '');

  const failed = (error: unknown) =>
    toast.error(
      error instanceof ApiError
        ? tErrors(errorKey(error), { ...error.details, defaultValue: error.message })
        : t('save.failed'),
    );

  const replace = async (widget: Widget, spec: WidgetSpec) => {
    setSaving(true);
    try {
      await updateWidget.mutateAsync({ spec: replacingSpec(question, spec) });
      toast.success(t('save.saved'));
      onOpenChange(false);
      await navigate(`/widgets/${widget.ulid}/edit`);
    } catch (error) {
      failed(error);
    } finally {
      setSaving(false);
    }
  };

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

      const widget = await createWidget.mutateAsync({
        ...widgetPayloadFor(question, name.trim() || defaultName, datasetUlid),
        ...(onlyThere && dashboard !== NO_DASHBOARD ? { dashboardUlid: dashboard } : {}),
      });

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
      failed(error);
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

        {replaceable && (
          <div className="flex items-start gap-2">
            <Switch id="explore-save-over" checked={replacing} onCheckedChange={setReplacing} />
            <Label htmlFor="explore-save-over" className="leading-snug">
              {t('save.over', { name: replaceable.name })}
              <span className="block text-xs font-normal text-muted-foreground">
                {t('save.overHint')}
              </span>
            </Label>
          </div>
        )}
        <div className={cn('flex flex-col gap-4', replaceable && replacing && 'hidden')}>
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

          {dashboard !== NO_DASHBOARD && (
            <div className="flex items-start gap-2">
              <Switch id="explore-only-there" checked={onlyThere} onCheckedChange={setOnlyThere} />
              <Label htmlFor="explore-only-there" className="leading-snug">
                {t('save.onlyThere')}
                <span className="block text-xs font-normal text-muted-foreground">
                  {t('save.onlyThereHint')}
                </span>
              </Label>
            </div>
          )}
        </div>

        <DialogFooter>
          <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
            {t('save.cancel')}
          </Button>
          <Button
            type="button"
            onClick={() =>
              void (replaceable?.spec && replacing
                ? replace(replaceable, replaceable.spec)
                : save())
            }
            disabled={saving}
          >
            {saving ? t('save.saving') : t('save.action')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
