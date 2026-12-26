/** The templates of a table, for who may change them. */
import { Download, FileText, Pencil, Tags, Trash2 } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { downloadBlob } from '@/lib/download';
import { exportFileName } from '@/shared/export/filename';
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/shared/ui/alert-dialog';
import { Button } from '@/shared/ui/button';
import { toast } from '@/shared/ui/sonner';
import { type DocumentTemplate, exportsApi } from '../api';
import { useDeleteTemplate, useTemplates } from '../queries';
import { useMessage } from '../useMessage';
import { LabelsForm, WordForm } from './TemplateForms';

/** Which form is open: of a template, or of a new one of a kind. */
type Writing = DocumentTemplate | 'word' | 'labels' | null;

export function Templates({ widget }: { widget: string }) {
  const { t } = useTranslation('exports');
  const { data } = useTemplates(widget);
  const [writing, setWriting] = useState<Writing>(null);
  const close = () => setWriting(null);
  if (!data?.mayEdit) return null;

  const form = (template: DocumentTemplate | null, isWord: boolean) => {
    const Form = isWord ? WordForm : LabelsForm;
    return (
      <Form
        key={template?.ulid ?? String(isWord)}
        widget={widget}
        template={template}
        onDone={close}
      />
    );
  };
  return (
    <section aria-label={t('templates.title')} className="min-w-0 space-y-3 border-t pt-4">
      <div>
        <h3 className="text-sm font-medium">{t('templates.title')}</h3>
        <p className="text-xs text-muted-foreground">{t('templates.description')}</p>
      </div>
      {data.documents.length > 0 && (
        <ul className="divide-y">
          {data.documents.map((template) => (
            <li key={template.ulid} className="py-2">
              {typeof writing === 'object' && writing?.ulid === template.ulid ? (
                form(template, template.kind === 'word')
              ) : (
                <Template widget={widget} template={template} onEdit={() => setWriting(template)} />
              )}
            </li>
          ))}
        </ul>
      )}
      {writing === 'word' || writing === 'labels' ? (
        form(null, writing === 'word')
      ) : (
        <div className="flex flex-wrap gap-2">
          <Button
            variant="outline"
            size="sm"
            className="max-sm:min-h-11"
            onClick={() => setWriting('word')}
          >
            <FileText aria-hidden className="h-4 w-4" />
            {t('templates.newWord')}
          </Button>
          <Button
            variant="outline"
            size="sm"
            className="max-sm:min-h-11"
            onClick={() => setWriting('labels')}
          >
            <Tags aria-hidden className="h-4 w-4" />
            {t('templates.newLabels')}
          </Button>
        </div>
      )}
    </section>
  );
}

function Template({
  widget,
  template,
  onEdit,
}: {
  widget: string;
  template: DocumentTemplate;
  onEdit: () => void;
}) {
  const { t } = useTranslation('exports');
  const [asking, setAsking] = useState(false);
  const remove = useDeleteTemplate(widget);
  const message = useMessage();
  const { name } = template;
  const icon = 'shrink-0 max-sm:h-11 max-sm:w-11';

  const save = async () => {
    try {
      downloadBlob(
        await exportsApi.templateFile(widget, template.ulid),
        `${exportFileName(name)}.docx`,
      );
    } catch (error) {
      toast.error(message(error));
    }
  };

  return (
    <div className="flex items-center gap-1">
      <div className="min-w-0 flex-1">
        <p className="truncate text-sm">{name}</p>
        <p className="text-xs text-muted-foreground">
          {t(template.kind === 'labels' ? 'templates.isLabels' : 'templates.isWord')}
        </p>
      </div>
      {template.kind === 'word' && (
        <Button
          variant="ghost"
          size="icon"
          className={icon}
          aria-label={t('downloadNamed', { name })}
          onClick={() => void save()}
        >
          <Download aria-hidden className="h-4 w-4" />
        </Button>
      )}
      <Button
        variant="ghost"
        size="icon"
        className={icon}
        aria-label={t('templates.editNamed', { name })}
        onClick={onEdit}
      >
        <Pencil aria-hidden className="h-4 w-4" />
      </Button>
      <Button
        variant="ghost"
        size="icon"
        className={icon}
        disabled={remove.isPending}
        aria-label={t('deleteNamed', { name })}
        onClick={() => setAsking(true)}
      >
        <Trash2 aria-hidden className="h-4 w-4" />
      </Button>
      <AlertDialog open={asking} onOpenChange={setAsking}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('closed.deleteTitle', { name })}</AlertDialogTitle>
            <AlertDialogDescription>{t('templates.deleteText')}</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t('common:cancel')}</AlertDialogCancel>
            <AlertDialogAction
              onClick={() =>
                remove.mutate(template.ulid, { onError: (error) => toast.error(message(error)) })
              }
            >
              {t('common:delete')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  );
}
