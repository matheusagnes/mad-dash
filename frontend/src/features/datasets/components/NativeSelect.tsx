import * as React from 'react';
import { cn } from '@/lib/cn';

export type NativeSelectProps = React.SelectHTMLAttributes<HTMLSelectElement>;

/**
 * Styled native <select> — the model builder deliberately uses native
 * selects for its many small pickers (join sides, columns, aggs, ops):
 * keyboard-complete, zero portal/pointer quirks, fully drivable in jsdom
 * tests via userEvent.selectOptions.
 */
export const NativeSelect = React.forwardRef<HTMLSelectElement, NativeSelectProps>(
  ({ className, ...props }, ref) => (
    <select
      ref={ref}
      className={cn(
        'flex h-9 rounded-md border border-input bg-background px-2 py-1 text-sm ring-offset-background transition-colors',
        'focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-2',
        'disabled:cursor-not-allowed disabled:opacity-50',
        className,
      )}
      {...props}
    />
  ),
);
NativeSelect.displayName = 'NativeSelect';
