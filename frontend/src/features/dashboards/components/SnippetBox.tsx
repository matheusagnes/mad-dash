/** What somebody copies to the page of their site. */
import { Copy } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Button } from '@/shared/ui/button';
import { toast } from '@/shared/ui/sonner';

export function SnippetBox({ snippet }: { snippet: string }) {
  const { t } = useTranslation('dash');

  const copy = async () => {
    try {
      await navigator.clipboard.writeText(snippet);
      toast.success(t('embedModal.copied'));
    } catch {
      toast.error(t('embedModal.copyFailed'));
    }
  };

  return (
    <div className="space-y-1.5">
      <div className="flex items-center justify-between">
        <p className="text-xs font-medium">{t('embedModal.snippetTitle')}</p>
        <Button variant="outline" size="sm" className="h-7 text-xs" onClick={() => void copy()}>
          <Copy className="h-3 w-3" />
          {t('embedModal.copy')}
        </Button>
      </div>
      <textarea
        aria-label={t('embedModal.snippetTitle')}
        readOnly
        className="h-44 w-full resize-none rounded-md border bg-secondary/30 p-2 font-mono text-[10px] leading-relaxed focus-visible:outline-none"
        value={snippet}
      />
      <p className="text-[10px] text-muted-foreground">{t('embedModal.snippetHint')}</p>
    </div>
  );
}
