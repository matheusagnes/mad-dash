import { useDatasources } from '@/features/datasources/queries';
import { useCurrentRole } from '@/features/organizations/queries';

/** The connections whose tables the person may name and explain. */
export function useDescribedSources(enabled = true) {
  const { can, role } = useCurrentRole();
  const sources = useDatasources(enabled);
  const all = can('data');

  return {
    isPending: sources.isPending,
    isSuccess: sources.isSuccess,
    data: (sources.data ?? []).filter(
      (source) =>
        all || (role !== 'viewer' && role !== null && source.permissions?.canManageAccess === true),
    ),
  };
}
