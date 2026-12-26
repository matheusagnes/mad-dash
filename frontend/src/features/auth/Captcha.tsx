import { useEffect, useRef, useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { Button } from '@/shared/ui/button';
import { useAuthOptions } from './password';

/** Both services offer the same calls. */
interface Service {
  render: (
    element: HTMLElement,
    options: {
      sitekey: string;
      language: string;
      theme: 'light' | 'dark';
      callback: (answer: string) => void;
      'expired-callback': () => void;
      'error-callback': () => void;
    },
  ) => string;
  remove: (id: string) => void;
}

const services = {
  turnstile: 'https://challenges.cloudflare.com/turnstile/v0/api.js?render=explicit',
  hcaptcha: 'https://js.hcaptcha.com/1/api.js?render=explicit&recaptchacompat=off',
};

declare global {
  interface Window {
    turnstile?: Service;
    hcaptcha?: Service;
  }
}

const loading = new Map<string, Promise<void>>();

/** The program of the other company only comes to an installation that turned it on. */
function load(address: string): Promise<void> {
  const known = loading.get(address);
  if (known) return known;
  const started = new Promise<void>((resolve, reject) => {
    const script = document.createElement('script');
    script.src = address;
    script.async = true;
    script.onload = () => resolve();
    script.onerror = () => {
      loading.delete(address);
      script.remove();
      reject(new Error('The captcha did not load.'));
    };
    document.head.append(script);
  });
  loading.set(address, started);
  return started;
}

function Captcha({
  provider,
  siteKey,
  onAnswer,
}: {
  provider: keyof typeof services;
  siteKey: string;
  onAnswer: (answer: string | null) => void;
}) {
  const { t, i18n } = useTranslation('auth');
  const place = useRef<HTMLDivElement>(null);
  const report = useRef(onAnswer);
  const [attempt, setAttempt] = useState(0);
  const [failed, setFailed] = useState(false);

  useEffect(() => {
    report.current = onAnswer;
  });

  useEffect(() => {
    let gone = false;
    let widget: string | undefined;
    const fail = () => {
      if (gone) return;
      report.current(null);
      setFailed(true);
    };
    load(services[provider])
      .then(() => {
        const service = window[provider];
        if (gone || place.current === null || service === undefined) return;
        widget = service.render(place.current, {
          sitekey: siteKey,
          language: i18n.language,
          theme: document.documentElement.classList.contains('dark') ? 'dark' : 'light',
          callback: (answer) => report.current(answer),
          'expired-callback': () => report.current(null),
          'error-callback': fail,
        });
      })
      .catch(fail);
    return () => {
      gone = true;
      if (widget !== undefined) window[provider]?.remove(widget);
    };
  }, [provider, siteKey, i18n.language, attempt]);

  if (failed) {
    return (
      <div role="alert" className="flex flex-col items-start gap-2 text-sm">
        <p className="font-medium text-destructive">{t('captcha.failed')}</p>
        <Button
          type="button"
          size="sm"
          variant="outline"
          onClick={() => {
            setFailed(false);
            setAttempt((count) => count + 1);
          }}
        >
          {t('common:retry')}
        </Button>
      </div>
    );
  }
  return <div ref={place} className="min-h-16" />;
}

/**
 * The question of an installation that has one. Each answer works once, so `again` asks for
 * another after the form was refused.
 */
export function useCaptcha(): {
  field: ReactNode;
  answer: { captcha?: string };
  waiting: boolean;
  again: () => void;
} {
  const option = useAuthOptions().data?.captcha;
  const [answer, setAnswer] = useState<string | null>(null);
  const [round, setRound] = useState(0);
  return {
    field: option ? <Captcha key={round} {...option} onAnswer={setAnswer} /> : null,
    answer: answer === null ? {} : { captcha: answer },
    waiting: option !== undefined && answer === null,
    again: () => {
      setAnswer(null);
      setRound((count) => count + 1);
    },
  };
}
