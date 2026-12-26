import { Eraser } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { ApiError } from '@/lib/http';
import { Button } from '@/shared/ui/button';
import { toast } from '@/shared/ui/sonner';
import { useClearCache } from '../queries';

/** `of` is `organization`, or the kind and the ULID of a connection or a dashboard. */
export function ClearCacheButton({ of }: { of: string }) {
  const { t } = useTranslation('cache');
  const { t: tErrors } = useTranslation('errors');
  const clear = useClearCache(of);

  return (
    <div className="flex flex-wrap items-center gap-3 border-t border-border pt-4">
      <Button
        variant="outline"
        disabled={clear.isPending}
        onClick={() =>
          clear.mutate(undefined, {
            onSuccess: () => toast.success(t('clear.done')),
            onError: (error) =>
              toast.error(
                tErrors(error instanceof ApiError ? error.code : 'http.unexpected', {
                  defaultValue: tErrors('http.unexpected'),
                }),
              ),
          })
        }
      >
        <Eraser className="h-4 w-4" aria-hidden="true" />
        {t('clear.button')}
      </Button>
      <p className="min-w-0 flex-1 basis-56 text-xs text-muted-foreground">{t('clear.help')}</p>
    </div>
  );
}
