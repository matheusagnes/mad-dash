/** The pages one by one on the whole screen, by the keys or the buttons. */
import * as DialogPrimitive from '@radix-ui/react-dialog';
import { ChevronLeft, ChevronRight, X } from 'lucide-react';
import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { BlockRenderer } from '@/shared/blocks/BlockRenderer';
import { Button } from '@/shared/ui/button';
import type { StudyPage } from './api';

const STEPS: Record<string, number> = {
  ArrowRight: 1,
  PageDown: 1,
  ArrowLeft: -1,
  PageUp: -1,
  Home: -Infinity,
  End: Infinity,
};

export function Slides({
  title,
  pages,
  onClose,
}: {
  title: string;
  pages: StudyPage[];
  onClose: () => void;
}) {
  const { t } = useTranslation('studies');
  const [at, setAt] = useState(0);
  const page = pages[at];
  const go = (steps: number) =>
    setAt((now) => Math.min(Math.max(now + steps, 0), pages.length - 1));

  useEffect(() => {
    // A phone may not have it, and then the slides fill the window.
    document.documentElement.requestFullscreen?.().catch(() => undefined);
    const onChange = () => {
      if (!document.fullscreenElement) onClose();
    };
    document.addEventListener('fullscreenchange', onChange);
    return () => {
      document.removeEventListener('fullscreenchange', onChange);
      if (document.fullscreenElement) void document.exitFullscreen().catch(() => undefined);
    };
    // Only when it opens and when it closes.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  return (
    <DialogPrimitive.Root open onOpenChange={(open) => !open && onClose()}>
      <DialogPrimitive.Portal>
        <DialogPrimitive.Content
          className="fixed inset-0 z-50 flex h-dvh min-w-0 flex-col bg-background focus:outline-none"
          aria-describedby={undefined}
          onKeyDown={(event) => {
            const steps = STEPS[event.key];
            if (steps === undefined) return;
            event.preventDefault();
            go(steps);
          }}
        >
          <header className="flex shrink-0 items-center gap-2 px-4 py-2">
            <DialogPrimitive.Title className="min-w-0 flex-1 truncate text-sm text-muted-foreground">
              {title}
            </DialogPrimitive.Title>
            <DialogPrimitive.Close asChild>
              <Button variant="ghost" size="icon" aria-label={t('common:close')}>
                <X aria-hidden className="h-4 w-4" />
              </Button>
            </DialogPrimitive.Close>
          </header>
          <div
            aria-live="polite"
            className="mx-auto flex min-h-0 w-full max-w-6xl flex-1 flex-col gap-3 px-4 pb-2 sm:px-10"
          >
            <h2 className="break-words text-2xl font-semibold sm:text-3xl">{page.title}</h2>
            <p className="break-words text-base text-muted-foreground sm:text-lg">{page.text}</p>
            <div key={at} className="cell-block md-blocks min-h-0 flex-1 overflow-auto">
              <BlockRenderer block={page.block} />
            </div>
          </div>
          <footer className="flex shrink-0 items-center justify-center gap-3 p-3">
            <Button
              variant="ghost"
              size="icon"
              disabled={at === 0}
              aria-label={t('slides.previous')}
              onClick={() => go(-1)}
            >
              <ChevronLeft aria-hidden className="h-5 w-5" />
            </Button>
            <span className="text-sm tabular-nums text-muted-foreground">
              {t('slides.at', { at: at + 1, total: pages.length })}
            </span>
            <Button
              variant="ghost"
              size="icon"
              disabled={at === pages.length - 1}
              aria-label={t('slides.next')}
              onClick={() => go(1)}
            >
              <ChevronRight aria-hidden className="h-5 w-5" />
            </Button>
          </footer>
        </DialogPrimitive.Content>
      </DialogPrimitive.Portal>
    </DialogPrimitive.Root>
  );
}
