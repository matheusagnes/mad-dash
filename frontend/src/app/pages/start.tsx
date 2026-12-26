import { Navigate } from 'react-router';
import { RouteFallback } from '@/app/layouts/RouteFallback';
import { useGovernanceHome } from '@/features/governance/queries';

/** Where somebody begins: at the dashboard that the organization chose, when they may open it. */
export function StartPage() {
  const home = useGovernanceHome();
  if (home.isPending) return <RouteFallback />;
  return (
    <Navigate to={home.data?.dashboard ? `/dashboards/${home.data.dashboard}` : '/home'} replace />
  );
}
