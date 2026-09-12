import { zodResolver } from '@hookform/resolvers/zod';
import { useQuery } from '@tanstack/react-query';
import { useState } from 'react';
import { useForm } from 'react-hook-form';
import { useTranslation } from 'react-i18next';
import { Link, useLocation, useNavigate } from 'react-router';
import { z } from 'zod';
import { ApiError, apiUrl } from '@/lib/http';
import { Button } from '@/shared/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/shared/ui/card';
import { Form, FormControl, FormField, FormItem, FormLabel, FormMessage } from '@/shared/ui/form';
import { Input } from '@/shared/ui/input';
import { authApi } from './api';
import { useSessionStore } from './session-store';

export function LoginPage() {
  const { t } = useTranslation('auth');
  const { t: tErrors } = useTranslation('errors');
  const navigate = useNavigate();
  const location = useLocation();
  const setSession = useSessionStore((state) => state.setSession);
  const [formError, setFormError] = useState<string | null>(null);

  // Instance-level OIDC config. Unauthenticated and effectively static, so it
  // is fetched once and never refetched; a failure simply hides the button
  // (an install without SSO is the common case, not an error worth showing).
  const { data: sso } = useQuery({
    queryKey: ['auth', 'sso-config'],
    queryFn: () => authApi.ssoConfig(),
    staleTime: Infinity,
    retry: false,
  });

  const schema = z.object({
    email: z.email(t('validation.emailInvalid')),
    password: z.string().min(8, t('validation.passwordMin')),
  });

  const form = useForm<z.infer<typeof schema>>({
    resolver: zodResolver(schema),
    defaultValues: { email: '', password: '' },
  });

  const onSubmit = form.handleSubmit(async (values) => {
    setFormError(null);
    try {
      const session = await authApi.login(values);
      setSession(session.user, session.token);
      const from = (location.state as { from?: string } | null)?.from;
      navigate(from ?? '/dashboards', { replace: true });
    } catch (error) {
      const code = error instanceof ApiError ? error.code : 'http.unexpected';
      setFormError(tErrors(code, { defaultValue: tErrors('http.unexpected') }));
    }
  });

  return (
    <Card className="w-full max-w-sm">
      <CardHeader>
        <CardTitle as="h1">{t('login.title')}</CardTitle>
        <CardDescription>{t('login.subtitle')}</CardDescription>
      </CardHeader>
      <CardContent>
        <Form {...form}>
          <form
            onSubmit={(event) => void onSubmit(event)}
            className="flex flex-col gap-4"
            noValidate
          >
            <FormField
              control={form.control}
              name="email"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('login.email')}</FormLabel>
                  <FormControl>
                    <Input type="email" autoComplete="email" autoFocus {...field} />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name="password"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('login.password')}</FormLabel>
                  <FormControl>
                    <Input type="password" autoComplete="current-password" {...field} />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />

            {formError && (
              <p role="alert" className="text-sm font-medium text-destructive">
                {formError}
              </p>
            )}

            <Button type="submit" disabled={form.formState.isSubmitting}>
              {form.formState.isSubmitting ? t('login.submitting') : t('login.submit')}
            </Button>
          </form>
        </Form>

        {(sso?.enabled === true || (sso?.saml?.length ?? 0) > 0) && (
          <>
            <div className="my-5 flex items-center gap-3">
              <span className="h-px flex-1 bg-border" />
              <span className="text-xs uppercase tracking-wide text-muted-foreground">
                {t('login.or')}
              </span>
              <span className="h-px flex-1 bg-border" />
            </div>

            <div className="flex flex-col gap-2">
              {/* A real navigation, not fetch: the identity provider takes the
                  tab over and hands it back to /sso/callback. */}
              {sso?.enabled === true && (
                <Button
                  type="button"
                  variant="outline"
                  className="w-full"
                  onClick={() => {
                    window.location.href = apiUrl('/api/v1/auth/oidc/redirect');
                  }}
                >
                  {t('login.ssoSubmit', { label: sso.label })}
                </Button>
              )}

              {/* One button per organization with SAML: the federation is
                  per-workspace, and nothing about an anonymous visitor tells
                  us which one is theirs. */}
              {(sso?.saml ?? []).map((option) => (
                <Button
                  key={option.loginUrl}
                  type="button"
                  variant="outline"
                  className="w-full"
                  onClick={() => {
                    window.location.href = option.loginUrl;
                  }}
                >
                  {t('login.samlSubmit', { name: option.name })}
                </Button>
              ))}
            </div>
          </>
        )}

        {sso?.registrationEnabled !== false && (
          <p className="mt-4 text-center text-sm text-muted-foreground">
            {t('login.noAccount')}{' '}
            <Link to="/register" className="font-medium text-primary hover:underline">
              {t('login.registerLink')}
            </Link>
          </p>
        )}
      </CardContent>
    </Card>
  );
}
