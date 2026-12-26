/**
 * /connections/new (create) and /connections/:ulid (role-aware detail).
 * Readers see schema and dependencies; authoring panels never mount for them.
 *
 * Create: just the form; on save it navigates to the edit page, where the
 * test panel and schema tab live (both need a persisted ulid).
 * Edit: tabs — "connection" (form + TestConnectionPanel + the admin-only
 * AccessSection) and "schema" (SchemaTree, mounted lazily on first open so
 * introspection only runs when the user asks for it), plus delete with
 * confirmation.
 *
 * AccessSection self-gates on the caller's role and renders nothing below
 * admin, so it is mounted unconditionally here.
 */
import { ArrowLeft, Trash2 } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, Navigate, useNavigate, useParams, useSearchParams } from 'react-router';
import { useCurrentRole } from '@/features/organizations/queries';
import { AccessSection } from '@/features/access/components/AccessSection';
import { DataSourceCacheSection } from '@/features/settings/components/DataSourceCacheSection';
import { ImpactNotice } from '@/features/lineage/components/ImpactNotice';
import { LineagePanel } from '@/features/lineage/components/LineagePanel';
import { TrashNotice } from '@/features/trash/components/TrashNotice';
import { ApiError } from '@/lib/http';
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
  AlertDialogTrigger,
} from '@/shared/ui/alert-dialog';
import { Button } from '@/shared/ui/button';
import { Badge } from '@/shared/ui/badge';
import { Skeleton } from '@/shared/ui/skeleton';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/shared/ui/tabs';
import { toast } from '@/shared/ui/sonner';
import { ConnectionForm } from '../components/ConnectionForm';
import { CustomerDatabasesSection } from '../components/CustomerDatabasesSection';
import { ReplaceConnectionDialog } from '../components/ReplaceConnectionDialog';
import { SchemaDiagram } from '../components/SchemaDiagram';
import { SchemaTree } from '../components/SchemaTree';
import { TestConnectionPanel } from '../components/TestConnectionPanel';
import { TargetsSection } from '@/features/writes/TargetsSection';
import { WriterLoginSection } from '@/features/writes/WriterLoginSection';
import { useDatasource, useDeleteDatasource } from '../queries';

export function DatasourceFormPage() {
  const { ulid } = useParams<{ ulid: string }>();
  const { role, isPending, isAdmin } = useCurrentRole();
  if (isPending) return <Skeleton className="h-40 w-full" />;
  const canEdit = role !== null && role !== 'viewer';
  if (!ulid && !canEdit) return <Navigate to="/connections" replace />;
  return <DatasourceDetail canEdit={canEdit} isAdmin={isAdmin} />;
}

function DatasourceDetail({ canEdit: canAuthor, isAdmin }: { canEdit: boolean; isAdmin: boolean }) {
  const { ulid } = useParams<{ ulid: string }>();
  const isEdit = Boolean(ulid);
  const { t } = useTranslation('connections');
  const { t: tCommon } = useTranslation('common');
  const { t: tErrors } = useTranslation('errors');
  const navigate = useNavigate();
  const [searchParams] = useSearchParams();

  const detail = useDatasource(isEdit ? ulid : undefined);
  const canEdit = canAuthor && detail.data?.permissions?.canEdit !== false;
  const deleteMutation = useDeleteDatasource();
  const [replacing, setReplacing] = useState(false);

  const onDelete = () => {
    if (!ulid || !isAdmin) return;
    deleteMutation.mutate(ulid, {
      onSuccess: () => {
        toast.success(t('form.deleted'));
        void navigate('/connections');
      },
      onError: (error) => {
        const code = error instanceof ApiError ? error.code : 'http.unexpected';
        toast.error(tErrors(code, { defaultValue: tErrors('http.unexpected') }));
      },
    });
  };

  const title = isEdit ? (detail.data?.name ?? t('form.editTitle')) : t('form.createTitle');

  return (
    <div className="mx-auto flex w-full max-w-2xl flex-col gap-6">
      <header className="flex items-center gap-3">
        <Button asChild variant="ghost" size="icon" aria-label={tCommon('back')}>
          <Link to="/connections">
            <ArrowLeft className="h-4 w-4" />
          </Link>
        </Button>
        <h1 title={title} className="min-w-0 flex-1 truncate text-xl font-semibold text-foreground">
          {title}
        </h1>
        {isAdmin && isEdit && detail.isSuccess && (
          <Button variant="outline" size="sm" onClick={() => setReplacing(true)}>
            {t('replace.open')}
          </Button>
        )}
        {replacing && detail.isSuccess && (
          <ReplaceConnectionDialog source={detail.data} onClose={() => setReplacing(false)} />
        )}
        {isAdmin && isEdit && detail.isSuccess && (
          <AlertDialog>
            <AlertDialogTrigger asChild>
              <Button
                variant="outline"
                size="sm"
                className="text-destructive hover:text-destructive"
                disabled={deleteMutation.isPending}
              >
                <Trash2 aria-hidden className="h-4 w-4" />
                {tCommon('delete')}
              </Button>
            </AlertDialogTrigger>
            <AlertDialogContent>
              <AlertDialogHeader>
                <AlertDialogTitle>{t('deleteConfirm.title')}</AlertDialogTitle>
                <AlertDialogDescription>{t('deleteConfirm.description')}</AlertDialogDescription>
                {ulid && <ImpactNotice type="datasource" ulid={ulid} />}
                <TrashNotice />
              </AlertDialogHeader>
              <AlertDialogFooter>
                <AlertDialogCancel>{tCommon('cancel')}</AlertDialogCancel>
                <AlertDialogAction
                  className="bg-destructive text-destructive-foreground hover:bg-destructive/90"
                  onClick={onDelete}
                >
                  {tCommon('delete')}
                </AlertDialogAction>
              </AlertDialogFooter>
            </AlertDialogContent>
          </AlertDialog>
        )}
      </header>

      {canEdit && !isEdit && (
        <ConnectionForm
          customer={searchParams.get('customer') ?? ''}
          onSaved={(saved) => void navigate(`/connections/${saved.ulid}`)}
        />
      )}

      {isEdit && detail.isPending && (
        <div className="flex flex-col gap-4" aria-hidden>
          <Skeleton className="h-9 w-64" />
          <Skeleton className="h-72 w-full" />
        </div>
      )}

      {isEdit && detail.isError && (
        <div className="flex flex-col items-start gap-3 rounded-lg border border-border p-6">
          <p role="alert" className="text-sm font-medium text-destructive">
            {detail.error instanceof ApiError && detail.error.status === 404
              ? t('form.notFound')
              : detail.error instanceof ApiError
                ? tErrors(detail.error.code, { defaultValue: tErrors('http.unexpected') })
                : tErrors('http.unexpected')}
          </p>
          <Button asChild variant="outline" size="sm">
            <Link to="/connections">{tCommon('back')}</Link>
          </Button>
        </div>
      )}

      {isEdit && detail.isSuccess && !canEdit && (
        <>
          <div className="flex flex-wrap items-center gap-2">
            <Badge variant="outline">{t(`engines.${detail.data.engine}`)}</Badge>
            <Badge variant="secondary">
              {t(`status.${detail.data.status}`, { defaultValue: t('status.unknown') })}
            </Badge>
            <p className="w-full text-sm text-muted-foreground">{t('form.viewerDescription')}</p>
          </div>
          <Tabs defaultValue="schema">
            <TabsList>
              <TabsTrigger value="schema">{t('tabs.schema')}</TabsTrigger>
              <TabsTrigger value="diagram">{t('tabs.diagram')}</TabsTrigger>
            </TabsList>
            <TabsContent value="schema" className="mt-4">
              <SchemaTree ulid={detail.data.ulid} name={detail.data.name} allowInsights={false} />
            </TabsContent>
            <TabsContent value="diagram" className="mt-4">
              <SchemaDiagram ulid={detail.data.ulid} />
            </TabsContent>
          </Tabs>
          <LineagePanel node={`datasource:${detail.data.ulid}`} />
        </>
      )}

      {canEdit && isEdit && detail.isSuccess && (
        <Tabs defaultValue="connection">
          <TabsList>
            <TabsTrigger value="connection">{t('tabs.connection')}</TabsTrigger>
            <TabsTrigger value="schema">{t('tabs.schema')}</TabsTrigger>
            <TabsTrigger value="diagram">{t('tabs.diagram')}</TabsTrigger>
            {isAdmin && detail.data.engine !== 'lake' && (
              <TabsTrigger value="writing">{t('tabs.writing')}</TabsTrigger>
            )}
          </TabsList>
          <TabsContent value="connection" className="mt-4 flex flex-col gap-6">
            {detail.data.engine === 'lake' ? (
              <div className="flex flex-col items-start gap-3 rounded-lg border border-border p-4 text-sm">
                <p>{t('lake.description')}</p>
                <Button asChild variant="outline" size="sm">
                  <Link to="/lake">{t('lake.open')}</Link>
                </Button>
              </div>
            ) : (
              <ConnectionForm key={detail.data.ulid} dataSource={detail.data} />
            )}
            <TestConnectionPanel ulid={detail.data.ulid} />
            {isAdmin && !detail.data.customer && (
              <CustomerDatabasesSection ulid={detail.data.ulid} />
            )}
            {/* Caching is a property of the CONNECTION, not of the credentials:
                one slow warehouse behind twenty dashboards is set once here. */}
            <DataSourceCacheSection dataSourceUlid={detail.data.ulid} />
            <AccessSection
              subject="datasources"
              ulid={detail.data.ulid}
              canManageAccess={detail.data.permissions?.canManageAccess}
            />
            <LineagePanel node={`datasource:${detail.data.ulid}`} />
          </TabsContent>
          <TabsContent value="schema" className="mt-4">
            <SchemaTree ulid={detail.data.ulid} name={detail.data.name} />
          </TabsContent>
          <TabsContent value="diagram" className="mt-4">
            <SchemaDiagram ulid={detail.data.ulid} />
          </TabsContent>
          {isAdmin && detail.data.engine !== 'lake' && (
            <TabsContent value="writing" className="mt-4 flex flex-col gap-6">
              <WriterLoginSection ulid={detail.data.ulid} />
              <TargetsSection ulid={detail.data.ulid} />
            </TabsContent>
          )}
        </Tabs>
      )}
    </div>
  );
}
