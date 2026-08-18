// Device preview switch for the dashboard editor.
//
// Authoring is desktop-first, but most people who READ a dashboard do it on a
// phone — so the editor has to answer "what will they see?" without a publish
// round-trip. It does that by narrowing the canvas container: the shared
// responsive resolver reacts to the measured width, so the preview is the
// real canvas at a different width, never a second renderer.
import { Monitor, Smartphone, Tablet } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { cn } from '@/lib/cn';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/shared/ui/tooltip';

export type PreviewViewport = 'desktop' | 'tablet' | 'phone';

/**
 * Content widths, chosen to land in the middle of each breakpoint band rather
 * than on its edge: 390 is the iPhone 14/15 width, 768 the classic tablet
 * portrait width.
 */
export const PREVIEW_WIDTHS: Record<PreviewViewport, number | null> = {
  desktop: null,
  tablet: 768,
  phone: 390,
};

const OPTIONS: Array<{ value: PreviewViewport; icon: typeof Monitor; labelKey: string }> = [
  { value: 'desktop', icon: Monitor, labelKey: 'mobile:preview.desktop' },
  { value: 'tablet', icon: Tablet, labelKey: 'mobile:preview.tablet' },
  { value: 'phone', icon: Smartphone, labelKey: 'mobile:preview.phone' },
];

interface Props {
  value: PreviewViewport;
  onChange: (value: PreviewViewport) => void;
}

export function ViewportPreviewToggle({ value, onChange }: Props) {
  const { t } = useTranslation();

  return (
    <div
      role="group"
      aria-label={t('mobile:preview.label')}
      className="flex overflow-hidden rounded-md border border-border"
    >
      {OPTIONS.map(({ value: option, icon: Icon, labelKey }) => (
        <Tooltip key={option}>
          <TooltipTrigger asChild>
            <button
              type="button"
              aria-pressed={value === option}
              aria-label={t(labelKey)}
              // A title keeps the hint reachable where a hover tooltip never
              // opens (touch), which is exactly where this control matters.
              title={t(labelKey)}
              className={cn(
                'grid h-9 w-11 place-items-center border-l border-border transition-colors first:border-l-0',
                value === option
                  ? 'bg-primary text-primary-foreground'
                  : 'bg-card text-muted-foreground hover:bg-secondary hover:text-foreground',
              )}
              onClick={() => onChange(option)}
            >
              <Icon className="h-4 w-4" />
            </button>
          </TooltipTrigger>
          <TooltipContent>{t(labelKey)}</TooltipContent>
        </Tooltip>
      ))}
    </div>
  );
}
