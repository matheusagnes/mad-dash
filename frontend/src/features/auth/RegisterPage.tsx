import { zodResolver } from '@hookform/resolvers/zod';
import { useState } from 'react';
import { useForm } from 'react-hook-form';
import { useTranslation } from 'react-i18next';
import { Link, useNavigate } from 'react-router';
import { z } from 'zod';
import { Button } from '@/shared/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/shared/ui/card';
import {
  Form,
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/shared/ui/form';
import { Input } from '@/shared/ui/input';
import { Skeleton } from '@/shared/ui/skeleton';
import { authApi } from './api';
import { useCaptcha } from './Captcha';
import { authProblem, passwordProblem, useAuthOptions } from './password';
import { keepReferral } from './referral';
import { useSessionStore } from './session-store';

export function RegisterPage() {
  const { t } = useTranslation('auth');
  const { t: tOnboarding } = useTranslation('onboarding');
  const navigate = useNavigate();
  const setSession = useSessionStore((state) => state.setSession);
  const [formError, setFormError] = useState<string | null>(null);
  const capabilities = useAuthOptions();
  const captcha = useCaptcha();
  const [referral] = useState(keepReferral);
  const min = capabilities.data?.passwordMin ?? 8;

  const schema = z
    .object({
      name: z.string().min(1, t('validation.nameRequired')),
      organizationName: z.string().min(1, t('validation.organizationRequired')),
      email: z.email(t('validation.emailInvalid')),
      password: z.string().min(min, t('validation.passwordMin', { min })),
      passwordConfirmation: z.string(),
    })
    .refine((values) => values.password === values.passwordConfirmation, {
      path: ['passwordConfirmation'],
      error: t('validation.passwordMismatch'),
    });

  const form = useForm<z.infer<typeof schema>>({
    resolver: zodResolver(schema),
    defaultValues: {
      name: '',
      organizationName: '',
      email: '',
      password: '',
      passwordConfirmation: '',
    },
  });

  const onSubmit = form.handleSubmit(async (values) => {
    setFormError(null);
    try {
      const session = await authApi.register({
        name: values.name,
        organizationName: values.organizationName,
        email: values.email,
        password: values.password,
        ...captcha.answer,
        ...(referral !== null && { referral }),
      });
      setSession(session.user, session.token);
      navigate('/dashboards', { replace: true });
    } catch (error) {
      captcha.again();
      const problem = passwordProblem(error, t);
      if (problem !== null) form.setError('password', { message: problem });
      else setFormError(authProblem(error, t));
    }
  });

  if (capabilities.isPending) return <Skeleton className="h-72 w-full max-w-sm" />;

  if (capabilities.isError || capabilities.data.registrationEnabled === false) {
    return (
      <Card className="w-full max-w-sm">
        <CardHeader>
          <CardTitle as="h1">
            {t(capabilities.isError ? 'register.unavailableTitle' : 'register.closedTitle')}
          </CardTitle>
          <CardDescription>
            {t(capabilities.isError ? 'register.unavailableHint' : 'register.closedHint')}
          </CardDescription>
        </CardHeader>
        <CardContent className="flex flex-col gap-3">
          {capabilities.isError && (
            <Button onClick={() => void capabilities.refetch()}>{t('common:retry')}</Button>
          )}
          <Button variant="outline" asChild>
            <Link to="/login">{t('register.loginLink')}</Link>
          </Button>
        </CardContent>
      </Card>
    );
  }

  return (
    <Card className="w-full max-w-sm">
      <CardHeader>
        <CardTitle as="h1">{t('register.title')}</CardTitle>
        <CardDescription>{t('register.subtitle')}</CardDescription>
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
              name="name"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('register.name')}</FormLabel>
                  <FormControl>
                    <Input autoComplete="name" autoFocus {...field} />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name="organizationName"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('register.organizationName')}</FormLabel>
                  <FormControl>
                    <Input autoComplete="organization" {...field} />
                  </FormControl>
                  {/* "Organização" is the first unexplained word a new user
                      meets, and it reads as a commitment. It is neither. */}
                  <FormDescription>{tOnboarding('register.organizationHint')}</FormDescription>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name="email"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('register.email')}</FormLabel>
                  <FormControl>
                    <Input type="email" autoComplete="email" {...field} />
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
                  <FormLabel>{t('register.password')}</FormLabel>
                  <FormControl>
                    <Input type="password" autoComplete="new-password" {...field} />
                  </FormControl>
                  {/* The minimum is stated up front rather than discovered by
                      failing the submit. */}
                  <FormDescription>{tOnboarding('register.passwordHint', { min })}</FormDescription>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name="passwordConfirmation"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('register.passwordConfirmation')}</FormLabel>
                  <FormControl>
                    <Input type="password" autoComplete="new-password" {...field} />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />

            {captcha.field}
            {formError && (
              <p role="alert" className="text-sm font-medium text-destructive">
                {formError}
              </p>
            )}

            <Button type="submit" disabled={form.formState.isSubmitting || captcha.waiting}>
              {form.formState.isSubmitting ? t('register.submitting') : t('register.submit')}
            </Button>
          </form>
        </Form>

        <p className="mt-4 text-center text-sm text-muted-foreground">
          {t('register.haveAccount')}{' '}
          <Link to="/login" className="font-medium text-primary hover:underline">
            {t('register.loginLink')}
          </Link>
        </p>
      </CardContent>
    </Card>
  );
}
