// Secondary actions of the dashboard view toolbar: versions, share,
// subscriptions, embed, XLSX and PDF.
//
// Two renderings of ONE action list, chosen by width, because six affordances
// do not fit next to a title on a phone. From `sm` up they are a row of
// icon+label buttons. Below it they collapse into a single overflow menu, so
// the toolbar is one line — a "…" button and the primary "Edit" — instead of
// two rows of icons above the dashboard the viewer came for.
//
// The list is declared once (`actions` below) and both renderings walk it:
// an action can never exist in one and be missing from the other.
import {
  Code2,
  Download,
  FileText,
  History,
  Loader2,
  Mail,
  MoreHorizontal,
  Pencil,
  Share2,
  type LucideIcon,
} from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { Button } from '@/shared/ui/button';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/shared/ui/dropdown-menu';

interface Props {
  dashboardUlid: string;
  /** Embedding is only offered for a dashboard that has a published version. */
  published: boolean;
  onShare: () => void;
  onSubscribe: () => void;
  onEmbed: () => void;
  onExportXlsx: () => void;
  onExportPdf: () => void;
  /** Non-null while a PDF export runs — replaces the PDF action. */
  pdfProgress: { done: number; total: number } | null;
  onCancelPdf: () => void;
}

interface Action {
  key: string;
  label: string;
  icon: LucideIcon;
  /** A navigation action renders as a link in both renderings. */
  to?: string;
  onSelect?: () => void;
}

export function ViewActions({
  dashboardUlid,
  published,
  onShare,
  onSubscribe,
  onEmbed,
  onExportXlsx,
  onExportPdf,
  pdfProgress,
  onCancelPdf,
}: Props) {
  const { t } = useTranslation('dash');

  const actions: Action[] = [
    {
      key: 'versions',
      label: t('versions'),
      icon: History,
      to: `/dashboards/${dashboardUlid}/versions`,
    },
    { key: 'share', label: t('share'), icon: Share2, onSelect: onShare },
    {
      key: 'subscribe',
      label: t('notifications:subscriptions.button'),
      icon: Mail,
      onSelect: onSubscribe,
    },
    ...(published ? [{ key: 'embed', label: t('embed'), icon: Code2, onSelect: onEmbed }] : []),
    { key: 'export', label: t('export'), icon: Download, onSelect: onExportXlsx },
    // While the export runs, the progress row below stands in for the action.
    ...(pdfProgress === null
      ? [{ key: 'pdf', label: t('pdf.button'), icon: FileText, onSelect: onExportPdf }]
      : []),
  ];

  const progress = pdfProgress && (
    <div className="flex items-center gap-2" role="status" aria-live="polite">
      <Loader2 className="h-4 w-4 animate-spin text-muted-foreground" aria-hidden="true" />
      <span className="text-xs text-muted-foreground">
        {t('pdf.progress', { done: pdfProgress.done, total: pdfProgress.total })}
      </span>
      <Button variant="ghost" size="sm" onClick={onCancelPdf}>
        {t('pdf.cancel')}
      </Button>
    </div>
  );

  return (
    <>
      {/* Wide: the full row, labels included. `contents` rather than `flex`
          so the buttons stay direct children of the toolbar's own wrapping
          flex row — six labelled buttons fit on one line on a laptop but not
          on a 768px tablet, and there they must wrap together WITH the
          primary, not push it onto a third line. */}
      <div className="hidden sm:contents" data-testid="view-actions-row">
        {actions.map(({ key, label, icon: Icon, to, onSelect }) =>
          to ? (
            <Button asChild key={key} variant="ghost">
              <Link to={to} aria-label={label} title={label}>
                <Icon className="h-4 w-4" /> {label}
              </Link>
            </Button>
          ) : (
            <Button key={key} variant="outline" onClick={onSelect} aria-label={label} title={label}>
              <Icon className="h-4 w-4" /> {label}
            </Button>
          ),
        )}
      </div>

      {/* Narrow: one trigger for the same list. */}
      <div className="sm:hidden" data-testid="view-actions-menu">
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button variant="outline" size="icon" aria-label={t('view.moreActions')}>
              <MoreHorizontal className="h-4 w-4" />
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end">
            {actions.map(({ key, label, icon: Icon, to, onSelect }) =>
              to ? (
                <DropdownMenuItem asChild key={key}>
                  <Link to={to}>
                    <Icon className="h-4 w-4" /> {label}
                  </Link>
                </DropdownMenuItem>
              ) : (
                <DropdownMenuItem key={key} onSelect={onSelect}>
                  <Icon className="h-4 w-4" /> {label}
                </DropdownMenuItem>
              ),
            )}
          </DropdownMenuContent>
        </DropdownMenu>
      </div>

      {progress}

      <Button asChild>
        <Link to={`/dashboards/${dashboardUlid}/edit`}>
          <Pencil className="h-4 w-4" /> {t('edit')}
        </Link>
      </Button>
    </>
  );
}
