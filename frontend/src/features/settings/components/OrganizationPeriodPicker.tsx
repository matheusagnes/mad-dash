import type { ComponentProps } from 'react';
import { PeriodPicker } from '@/shared/period/PeriodPicker';
import { useCurrentOrganization } from '../queries';

/** The date picker of the studio, with the days of the organization. */
export function OrganizationPeriodPicker(props: Omit<ComponentProps<typeof PeriodPicker>, 'zone'>) {
  return <PeriodPicker {...props} zone={useCurrentOrganization().data?.timezone} />;
}
