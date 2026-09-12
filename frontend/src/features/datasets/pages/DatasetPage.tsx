import { Navigate, useParams } from 'react-router';
import { useCurrentRole } from '@/features/organizations/queries';
import { useDataset } from '../queries';
import { Skeleton } from '@/shared/ui/skeleton';
import { DatasetBuilderPage } from './DatasetBuilderPage';
import { DatasetReaderPage } from './DatasetReaderPage';

/** Keep existing model URLs useful for readers without mounting the editor. */
export function DatasetPage() {
  const { ulid } = useParams<{ ulid: string }>();
  const { role, isPending } = useCurrentRole();
  const detail = useDataset(role && role !== 'viewer' ? ulid : undefined);
  if (ulid && role && role !== 'viewer' && detail.isPending)
    return <Skeleton className="h-40 w-full" />;
  if (isPending) return <Skeleton className="h-40 w-full" />;
  if (
    role === null ||
    role === 'viewer' ||
    detail.data?.permissions?.canEdit === false ||
    detail.isError
  ) {
    return ulid ? <DatasetReaderPage ulid={ulid} /> : <Navigate to="/models" replace />;
  }
  return <DatasetBuilderPage />;
}
