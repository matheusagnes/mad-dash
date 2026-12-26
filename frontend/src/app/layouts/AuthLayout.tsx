import type { ReactNode } from 'react';
import { Outlet } from 'react-router';
import { useAuthOptions } from '@/features/auth/password';
import { BrandMark } from '@/features/brand/BrandMark';
import { useStudioBrand } from '@/features/brand/studio-look';

export function AuthLayout() {
  return (
    <AuthShell>
      <Outlet />
    </AuthShell>
  );
}

/** The logo over one card: signing in, and what comes before the studio opens. */
export function AuthShell({ children }: { children: ReactNode }) {
  const brand = useAuthOptions().data?.brand;
  useStudioBrand(brand);
  return (
    <main className="flex min-h-screen flex-col items-center justify-center bg-background px-4 py-10">
      <div className="mb-8 flex items-center gap-2.5">
        <BrandMark brand={brand} />
      </div>
      {children}
    </main>
  );
}
