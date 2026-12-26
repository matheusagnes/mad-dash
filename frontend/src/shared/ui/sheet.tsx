/**
 * Sheet — a dialog that enters from an edge instead of the centre.
 *
 * Built on the same Radix Dialog primitive the modals use (focus trap, scroll
 * lock, Escape, `aria-modal`), so it costs no new dependency and behaves like
 * every other overlay in the studio. It exists because a centred dialog is
 * the wrong shape on a phone: the navigation belongs to the left edge, and a
 * filter panel belongs to the bottom, within thumb reach.
 */
import * as DialogPrimitive from '@radix-ui/react-dialog';
import { X } from 'lucide-react';
import * as React from 'react';
import { useTranslation } from 'react-i18next';
import { cn } from '@/lib/cn';
import { RememberFocus, useReturnFocus } from '@/shared/ui/return-focus';

export const Sheet = DialogPrimitive.Root;
export const SheetTrigger = DialogPrimitive.Trigger;
export const SheetClose = DialogPrimitive.Close;

export type SheetSide = 'left' | 'right' | 'bottom';

const SIDE_CLASSES: Record<SheetSide, string> = {
  left: 'inset-y-0 left-0 h-full w-[17rem] max-w-[85vw] border-r data-[state=open]:animate-in data-[state=open]:slide-in-from-left data-[state=closed]:animate-out data-[state=closed]:slide-out-to-left',
  right:
    'inset-y-0 right-0 h-full w-[22rem] max-w-[92vw] border-l data-[state=open]:animate-in data-[state=open]:slide-in-from-right data-[state=closed]:animate-out data-[state=closed]:slide-out-to-right',
  bottom:
    'inset-x-0 bottom-0 max-h-[85vh] w-full rounded-t-2xl border-t data-[state=open]:animate-in data-[state=open]:slide-in-from-bottom data-[state=closed]:animate-out data-[state=closed]:slide-out-to-bottom',
};

export const SheetContent = React.forwardRef<
  React.ComponentRef<typeof DialogPrimitive.Content>,
  React.ComponentPropsWithoutRef<typeof DialogPrimitive.Content> & {
    side?: SheetSide;
    /** Hide the built-in ✕ when the sheet's own header already offers one. */
    hideClose?: boolean;
  }
>(({ className, children, side = 'left', hideClose = false, onCloseAutoFocus, ...props }, ref) => {
  const { t } = useTranslation();
  const { openers, giveBack } = useReturnFocus(onCloseAutoFocus);
  return (
    <DialogPrimitive.Portal>
      <DialogPrimitive.Overlay
        className={cn(
          'fixed inset-0 z-50 bg-black/50 backdrop-blur-sm',
          'data-[state=open]:animate-in data-[state=closed]:animate-out data-[state=closed]:fade-out-0 data-[state=open]:fade-in-0',
        )}
      />
      <DialogPrimitive.Content
        ref={ref}
        className={cn(
          'fixed z-50 flex flex-col overflow-y-auto border-border bg-background shadow-lg',
          SIDE_CLASSES[side],
          className,
        )}
        {...props}
        onCloseAutoFocus={giveBack}
      >
        <RememberFocus openersRef={openers} />
        {children}
        {!hideClose && (
          // 44px target: this is the primary way out of a full-height sheet on
          // a touch screen.
          <DialogPrimitive.Close className="absolute right-2 top-2 grid h-11 w-11 place-items-center rounded-md text-muted-foreground transition-colors hover:bg-secondary hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring">
            <X className="h-5 w-5" />
            <span className="sr-only">{t('common:close')}</span>
          </DialogPrimitive.Close>
        )}
      </DialogPrimitive.Content>
    </DialogPrimitive.Portal>
  );
});
SheetContent.displayName = 'SheetContent';

export const SheetTitle = DialogPrimitive.Title;
export const SheetDescription = DialogPrimitive.Description;
