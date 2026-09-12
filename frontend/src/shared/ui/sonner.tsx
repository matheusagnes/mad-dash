/**
 * sonner re-export — the Toaster is themed by the caller (providers.tsx
 * passes the ui-store theme) so this file stays store-free and reusable.
 */
import { Toaster as SonnerToaster, toast } from 'sonner';
import type { ComponentProps, CSSProperties } from 'react';

export type ToasterProps = ComponentProps<typeof SonnerToaster>;

export function Toaster(props: ToasterProps) {
  return (
    <SonnerToaster
      className="toaster group"
      toastOptions={{
        classNames: {
          toast:
            'group toast group-[.toaster]:border-border group-[.toaster]:bg-background group-[.toaster]:text-foreground group-[.toaster]:shadow-lg',
          description: 'group-[.toast]:text-muted-foreground',
          actionButton: 'group-[.toast]:bg-primary group-[.toast]:text-primary-foreground',
          cancelButton: 'group-[.toast]:bg-secondary group-[.toast]:text-secondary-foreground',
        },
      }}
      {...props}
      style={{ '--success-text': 'var(--pos)', ...props.style } as CSSProperties}
    />
  );
}

export { toast };
