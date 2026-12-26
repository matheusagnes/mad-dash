/**
 * /conectar: a program sent the person here to ask for access to their account. The name is what the
 * program says of itself, so the page also shows who gets the answer, which it cannot make up.
 */
import { useMutation, useQuery } from '@tanstack/react-query';
import { type ReactNode, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useLocation } from 'react-router';
import { useSessionStore } from '@/features/auth/session-store';
import { organizationsApi } from '@/features/organizations/api';
import { MEMBERSHIP_STALE_MS, organizationKeys } from '@/features/organizations/queries';
import { WorkspaceSwitcher } from '@/features/organizations/WorkspaceSwitcher';
import { ApiError } from '@/lib/http';
import { Button } from '@/shared/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/shared/ui/card';
import { Checkbox } from '@/shared/ui/checkbox';
import { Skeleton } from '@/shared/ui/skeleton';
import { mcpApi } from './api';
import { mcpKeys } from './queries';
import type { McpScope } from './types';

function Shell({
  title,
  hint,
  children,
}: {
  title: string;
  hint?: ReactNode;
  children?: ReactNode;
}) {
  return (
    <Card className="w-full max-w-md">
      <CardHeader>
        <CardTitle as="h1" className="break-words">
          {title}
        </CardTitle>
        {hint && <CardDescription className="break-words">{hint}</CardDescription>}
      </CardHeader>
      <CardContent className="flex flex-col gap-5">{children}</CardContent>
    </Card>
  );
}

export function ConnectProgramPage() {
  const { t } = useTranslation('settings');
  const { search } = useLocation();
  const email = useSessionStore((state) => state.user?.email);
  const membership = useQuery({
    queryKey: organizationKeys.membership(),
    queryFn: organizationsApi.membership,
    staleTime: MEMBERSHIP_STALE_MS,
  });
  const organizations = membership.data?.organizations ?? [];
  const asked = useQuery({
    queryKey: [...mcpKeys.all, 'authorization', search],
    queryFn: () => mcpApi.authorization(search),
    retry: false,
  });
  const [chosen, setChosen] = useState<McpScope[] | null>(null);
  const answer = useMutation({
    mutationFn: (decided: { agree: boolean; scopes: McpScope[] }) =>
      mcpApi.authorize({ ...Object.fromEntries(new URLSearchParams(search)), ...decided }),
    onSuccess: ({ goTo }) => window.location.assign(goTo),
  });

  if (asked.isPending) {
    return (
      <Shell title={t('mcp.connect.loading')}>
        <Skeleton className="h-40 w-full" />
      </Shell>
    );
  }
  if (asked.isError) {
    const wrong = asked.error instanceof ApiError && asked.error.code === 'mcp.connection_invalid';
    return (
      <Shell
        title={t('mcp.connect.invalid')}
        hint={t(wrong ? 'mcp.connect.invalidHint' : 'mcp.connect.failed')}
      >
        <div className="flex flex-wrap gap-2">
          {!wrong && <Button onClick={() => void asked.refetch()}>{t('common:retry')}</Button>}
          <Button asChild variant="outline">
            <Link to="/home">{t('mcp.connect.studio')}</Link>
          </Button>
        </div>
      </Shell>
    );
  }

  const { program, goesTo, connects } = asked.data;
  const scopes: McpScope[] =
    chosen ?? asked.data.scopes.filter((scope) => scope.asked).map((scope) => scope.name);
  if (answer.isSuccess) {
    return (
      <Shell
        title={t(answer.variables.agree ? 'mcp.connect.done' : 'mcp.connect.denied', { program })}
        hint={t('mcp.connect.close')}
      />
    );
  }

  return (
    <Shell
      title={t('mcp.connect.title', { program })}
      hint={t('mcp.connect.hint', { program, address: goesTo })}
    >
      <dl className="flex flex-col gap-2 rounded-md border p-3 text-sm">
        <div className="flex flex-wrap justify-between gap-2">
          <dt className="text-muted-foreground">{t('mcp.connect.account')}</dt>
          <dd className="min-w-0 break-all">{email}</dd>
        </div>
        <div className="flex flex-wrap items-center justify-between gap-2">
          <dt className="text-muted-foreground">{t('mcp.connect.organization')}</dt>
          <dd className="min-w-0 break-words">
            {organizations.length > 1 ? (
              <div className="-mr-2">
                <WorkspaceSwitcher stay />
              </div>
            ) : (
              organizations.find((organization) => organization.current)?.name
            )}
          </dd>
        </div>
      </dl>

      {connects ? (
        <fieldset className="flex flex-col gap-2">
          <legend className="mb-2 text-sm font-medium">{t('mcp.connect.may')}</legend>
          {asked.data.scopes.map(({ name, tools }) => (
            <div key={name} className="rounded-md border p-3">
              <label className="flex cursor-pointer items-start gap-3">
                <Checkbox
                  className="mt-0.5"
                  checked={name === 'read' || scopes.includes(name)}
                  // Without it the program could do nothing.
                  disabled={name === 'read'}
                  aria-describedby={`scope-${name}`}
                  onCheckedChange={(checked) =>
                    setChosen(
                      checked === true
                        ? [...scopes, name]
                        : scopes.filter((scope) => scope !== name),
                    )
                  }
                />
                <span className="min-w-0 flex-1 text-sm">
                  <span className="font-medium">{t(`mcp.scopes.${name}.title`)}</span>
                  <span id={`scope-${name}`} className="block text-muted-foreground">
                    {t(`mcp.scopes.${name}.hint`)}
                  </span>
                </span>
              </label>
              <details className="ml-7 mt-1 text-xs text-muted-foreground">
                <summary className="cursor-pointer">
                  {t('mcp.connect.tools', { count: tools.length })}
                </summary>
                <p className="mt-1 break-words font-mono">{tools.join(', ')}</p>
              </details>
            </div>
          ))}
          <p className="text-sm text-muted-foreground">{t('mcp.connect.limits')}</p>
        </fieldset>
      ) : (
        <p role="alert" className="text-sm">
          {t('mcp.connect.forbidden')}
        </p>
      )}

      {answer.isError && (
        <p role="alert" className="text-sm text-destructive">
          {t('mcp.connect.failed')}
        </p>
      )}
      <div className="flex flex-wrap justify-end gap-2">
        <Button
          variant="outline"
          disabled={answer.isPending}
          onClick={() => answer.mutate({ agree: false, scopes: [] })}
        >
          {t('mcp.connect.deny')}
        </Button>
        {connects && (
          <Button
            disabled={answer.isPending}
            onClick={() => answer.mutate({ agree: true, scopes })}
          >
            {t('mcp.connect.allow')}
          </Button>
        )}
      </div>
    </Shell>
  );
}
