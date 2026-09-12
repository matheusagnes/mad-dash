import { Navigate, Outlet } from 'react-router';
import { Skeleton } from '@/shared/ui/skeleton';
import { useCurrentRole } from './queries';

/** Creation pages must not mount their queries or effects for a reader. */
export function RequireEditor() {
  const { role, isPending } = useCurrentRole();
  if (isPending) return <Skeleton className="h-40 w-full" />;
  if (role === null || role === 'viewer') return <Navigate to="/home" replace />;
  return <Outlet />;
}
