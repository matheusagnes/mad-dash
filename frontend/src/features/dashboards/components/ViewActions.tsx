// Reading prioritizes refresh and sharing. Distribution, exports and history
// use one keyboard-accessible menu at every viewport width.
import {
  BellRing,
  Code2,
  Copy,
  Download,
  FileText,
  History,
  LayoutTemplate,
  Link2,
  Loader2,
  Mail,
  Maximize2,
  MonitorPlay,
  MoreHorizontal,
  Pencil,
  Presentation,
  RefreshCw,
  Share2,
} from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import type { PdfProgress } from '@/features/exports/useDashboardPdf';
import { PHONE, useMediaQuery } from '@/lib/use-media-query';
import { Button } from '@/shared/ui/button';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/shared/ui/dropdown-menu';

interface Props {
  dashboardUlid: string;
  published: boolean;
  canEdit: boolean;
  canDistribute?: boolean;
  canDownload?: boolean;
  hasVersions?: boolean;
  /** Whether it is a template of the customers. Left out when there are no customers. */
  template?: boolean;
  onMakeTemplate?: () => void;
  onShare: () => void;
  onSubscribe: () => void;
  onEmbed: () => void;
  onExportXlsx: () => void;
  onExportPdf: () => void;
  /** These three have no place in the page of another system. */
  onPresent?: () => void;
  onTv?: () => void;
  /** The address of the dashboard as it is on the screen. */
  onCopyAddress?: () => void;
  /** What the person wants to be told of, by email. */
  onNotices?: () => void;
  /** Asks the assistant for a presentation. Absent where there is no assistant. */
  onTell?: () => void;
  onDuplicate?: () => void;
  onRefresh: () => void;
  refreshing: boolean;
  pdfProgress: PdfProgress | null;
  onCancelPdf: () => void;
}

export function ViewActions({
  dashboardUlid,
  published,
  canEdit,
  canDistribute = true,
  canDownload = true,
  hasVersions = true,
  template,
  onMakeTemplate,
  onShare,
  onSubscribe,
  onEmbed,
  onExportXlsx,
  onExportPdf,
  onPresent,
  onTv,
  onCopyAddress,
  onNotices,
  onTell,
  onDuplicate,
  onRefresh,
  refreshing,
  pdfProgress,
  onCancelPdf,
}: Props) {
  const { t } = useTranslation('dash');
  const isPhone = useMediaQuery(PHONE);
  const hasMenu = canEdit || canDownload || hasVersions || onCopyAddress || onTv || onDuplicate;
  return (
    <>
      <Button
        variant="outline"
        size="icon"
        onClick={onRefresh}
        disabled={refreshing}
        aria-label={t(refreshing ? 'view.refreshing' : 'view.refreshResults')}
        title={t('view.refreshHint')}
      >
        <RefreshCw className={`h-4 w-4 ${refreshing ? 'animate-spin' : ''}`} aria-hidden />
      </Button>
      {onPresent && (
        <Button
          variant="outline"
          size="icon"
          onClick={onPresent}
          aria-label={t('present.start')}
          title={t('present.start')}
        >
          <Maximize2 className="h-4 w-4" aria-hidden />
        </Button>
      )}
      {onNotices && (
        <Button
          variant="outline"
          size="icon"
          onClick={onNotices}
          aria-label={t('notifications:own.button')}
          title={t('notifications:own.button')}
        >
          <BellRing className="h-4 w-4" aria-hidden />
        </Button>
      )}
      {canEdit && canDistribute && (
        <Button variant="outline" onClick={onShare}>
          <Share2 className="h-4 w-4" aria-hidden /> {t('share')}
        </Button>
      )}
      {hasMenu && (
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button variant="outline" size="icon" aria-label={t('view.moreActions')}>
              <MoreHorizontal className="h-4 w-4" aria-hidden />
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end">
            {canEdit && isPhone && (
              <>
                <DropdownMenuItem asChild>
                  <Link to={`/dashboards/${dashboardUlid}/edit`}>
                    <Pencil className="h-4 w-4" />
                    {t('edit')}
                  </Link>
                </DropdownMenuItem>
                <DropdownMenuSeparator />
              </>
            )}
            {canEdit && canDistribute && (
              <>
                <DropdownMenuLabel>{t('view.distribution')}</DropdownMenuLabel>
                <DropdownMenuItem onSelect={onSubscribe}>
                  <Mail className="h-4 w-4" />
                  {t('notifications:subscriptions.button')}
                </DropdownMenuItem>
                {published && (
                  <DropdownMenuItem onSelect={onEmbed}>
                    <Code2 className="h-4 w-4" />
                    {t('embed')}
                  </DropdownMenuItem>
                )}
                <DropdownMenuSeparator />
              </>
            )}
            {canDownload && (
              <>
                <DropdownMenuLabel>{t('view.downloads')}</DropdownMenuLabel>
                <DropdownMenuItem onSelect={onExportXlsx}>
                  <Download className="h-4 w-4" />
                  {t('view.exportXlsx')}
                </DropdownMenuItem>
                <DropdownMenuItem onSelect={onExportPdf} disabled={pdfProgress !== null}>
                  <FileText className="h-4 w-4" />
                  {t('pdf.button')}
                </DropdownMenuItem>
                <DropdownMenuSeparator />
              </>
            )}
            {onCopyAddress && (
              <DropdownMenuItem onSelect={onCopyAddress}>
                <Link2 className="h-4 w-4" />
                {t('view.copyAddress')}
              </DropdownMenuItem>
            )}
            {onTv && (
              <DropdownMenuItem onSelect={onTv}>
                <MonitorPlay className="h-4 w-4" />
                {t('tv:title')}
              </DropdownMenuItem>
            )}
            {onTell && (
              <DropdownMenuItem onSelect={onTell}>
                <Presentation className="h-4 w-4" />
                {t('studies:presenting.button')}
              </DropdownMenuItem>
            )}
            {onDuplicate && (
              <DropdownMenuItem onSelect={onDuplicate}>
                <Copy className="h-4 w-4" />
                {t('duplicate.action')}
              </DropdownMenuItem>
            )}
            {hasVersions && (
              <DropdownMenuItem asChild>
                <Link to={`/dashboards/${dashboardUlid}/versions`}>
                  <History className="h-4 w-4" />
                  {t('versions')}
                </Link>
              </DropdownMenuItem>
            )}
            {canEdit &&
              template !== undefined &&
              (template ? (
                <DropdownMenuItem asChild>
                  <Link to={`/customers/templates/${dashboardUlid}`}>
                    <LayoutTemplate className="h-4 w-4" />
                    {t('templates:copiesOf')}
                  </Link>
                </DropdownMenuItem>
              ) : (
                <DropdownMenuItem onSelect={onMakeTemplate}>
                  <LayoutTemplate className="h-4 w-4" />
                  {t('templates:makeOne')}
                </DropdownMenuItem>
              ))}
          </DropdownMenuContent>
        </DropdownMenu>
      )}
      {canEdit && !isPhone && (
        <Button asChild variant="ghost">
          <Link to={`/dashboards/${dashboardUlid}/edit`}>
            <Pencil className="h-4 w-4" aria-hidden />
            {t('edit')}
          </Link>
        </Button>
      )}
      {pdfProgress && (
        <div className="flex flex-wrap items-center gap-2" role="status" aria-live="polite">
          <Loader2 className="h-4 w-4 animate-spin text-muted-foreground" aria-hidden />
          <span className="text-xs text-muted-foreground">
            {pdfProgress.total > 0 ? t('pdf.progress', { ...pdfProgress }) : t('pdf.waiting')}
          </span>
          <Button variant="ghost" size="sm" onClick={onCancelPdf}>
            {t('pdf.cancel')}
          </Button>
        </div>
      )}
    </>
  );
}
