import { type FormEvent, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { PublicApiError } from '../api';
import { usePublicStore } from '../store';

/** What a link with a password shows before it: not even the name of the dashboard. */
export function PublicPassword() {
  const { t } = useTranslation('pub');
  const [password, setPassword] = useState('');
  const [problem, setProblem] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    setBusy(true);
    setProblem(null);
    try {
      await usePublicStore.getState().unlock(password);
    } catch (error) {
      const status = error instanceof PublicApiError ? error.status : 0;
      if (status === 404) {
        // It ended while they were typing.
        usePublicStore.setState({ status: 'gone' });
        return;
      }
      setProblem(
        t(
          status === 422
            ? 'password.wrong'
            : status === 429
              ? 'password.tooMany'
              : 'password.failed',
        ),
      );
      setBusy(false);
    }
  };

  return (
    <main className="embed-state">
      <form className="pub-password" onSubmit={(event) => void submit(event)}>
        <h1 className="embed-state__title">{t('password.title')}</h1>
        <p className="embed-state__desc">{t('password.desc')}</p>
        <label className="pub-password__label" htmlFor="link-password">
          {t('password.label')}
        </label>
        <input
          id="link-password"
          className="pub-password__input"
          type="password"
          autoComplete="off"
          autoFocus
          required
          value={password}
          aria-invalid={problem !== null}
          aria-describedby={problem === null ? undefined : 'link-password-problem'}
          onChange={(event) => setPassword(event.target.value)}
        />
        {problem !== null && (
          <p className="pub-password__problem" id="link-password-problem" role="alert">
            {problem}
          </p>
        )}
        <button className="pub-password__open" type="submit" disabled={busy}>
          {t(busy ? 'password.opening' : 'password.open')}
        </button>
      </form>
    </main>
  );
}
