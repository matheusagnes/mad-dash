import { BarChart3 } from 'lucide-react';
import type { ReactNode } from 'react';
import { Outlet } from 'react-router';

const APP_NAME = import.meta.env.VITE_APP_NAME ?? 'mad-dash';

export function AuthLayout() {
  return (
    <AuthShell>
      <Outlet />
    </AuthShell>
  );
}

/** The logo over one card: signing in, and what comes before the studio opens. */
export function AuthShell({ children }: { children: ReactNode }) {
  return (
    <main className="flex min-h-screen flex-col items-center justify-center bg-background px-4 py-10">
      <div className="mb-8 flex items-center gap-2.5">
        <span className="flex h-9 w-9 items-center justify-center rounded-lg bg-primary text-primary-foreground">
          <BarChart3 className="h-5 w-5" />
        </span>
        <span className="text-xl font-bold tracking-tight text-foreground">{APP_NAME}</span>
      </div>
      {children}
    </main>
  );
}
