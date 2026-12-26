import { apiUrl } from '@/lib/http';
import { BrandLogo } from '@/shared/layout/BrandLogo';
import type { Customer } from './api';

/** The first letter in its color, for who has no logo of its own. */
export function CustomerMark({ customer }: { customer: Pick<Customer, 'name' | 'brand'> }) {
  const accent = customer.brand?.accent;
  return (
    <span
      aria-hidden
      className="flex h-10 w-10 shrink-0 items-center justify-center rounded-lg bg-primary text-base font-bold text-primary-foreground"
      style={accent && { backgroundColor: accent.light, color: accent.onLight }}
    >
      {customer.name.trim().slice(0, 1).toUpperCase()}
    </span>
  );
}

/** Only for a logo of the customer itself: the one of the organization says nothing here. */
export function CustomerLogo({ customer }: { customer: Pick<Customer, 'name' | 'brand'> }) {
  if (!customer.brand?.logo && !customer.brand?.logoDark) return null;
  return <BrandLogo brand={customer.brand} base={apiUrl('')} name={customer.name} />;
}
