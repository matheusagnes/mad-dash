import { ArrowLeft } from 'lucide-react';
import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, Outlet, useLocation, useSearchParams } from 'react-router';
import { useStudioBrand } from '@/features/brand/studio-look';
import { useOpenCustomer } from '@/features/customers/open-customer';
import { useReach } from '@/features/organizations/queries';
import { useCurrentOrganization } from '@/features/settings/queries';
import { applyPalette } from '@/shared/blocks/palette';

/** The colors of whose the page is, and the way back to the folders. */
export function InsideLayout() {
  const { t } = useTranslation('common');
  const { inside } = useReach();
  const { external, customer } = useOpenCustomer();
  const organization = useCurrentOrganization().data;
  const { pathname, search } = useLocation();
  const [params] = useSearchParams();
  const [folder, setFolder] = useState('');
  const isList = pathname === '/';
  const isEditing = pathname.endsWith('/edit');
  /** The one that the question is for. */
  const asked = pathname === '/explore' ? params.get('dashboard') : null;
  const palette = organization?.palette;
  useStudioBrand(external ? customer?.brand : organization?.brand);
  useEffect(() => {
    applyPalette(palette);
    return () => applyPalette(null);
  }, [palette]);
  if (isList && folder !== search) setFolder(search);

  return (
    <main className="min-h-screen bg-background p-4">
      {/* The editor has its own way out, which saves first. */}
      {!isList && !isEditing && (asked || inside?.includes('browse')) && (
        <Link
          to={asked ? `/dashboards/${asked}` : { pathname: '/', search: folder }}
          className="mb-3 inline-flex min-h-9 items-center gap-1.5 rounded text-sm text-muted-foreground hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
        >
          <ArrowLeft className="h-4 w-4" aria-hidden />
          {t(asked ? 'inside.backToDashboard' : 'inside.back')}
        </Link>
      )}
      <Outlet />
    </main>
  );
}
