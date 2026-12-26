import { Check, ChevronsUpDown } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { useNavigate } from 'react-router';
import { Button } from '@/shared/ui/button';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuTrigger,
} from '@/shared/ui/dropdown-menu';
import { chooseCustomer, useOpenCustomer } from './open-customer';

/** For who is of more than one customer. */
export function CustomerSwitcher() {
  const { t } = useTranslation('customers');
  const navigate = useNavigate();
  const { customer, customers } = useOpenCustomer();
  if (!customer || customers.length < 2) return null;
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button
          variant="ghost"
          className="h-11 min-w-0 max-w-36 gap-2 px-2 sm:max-w-56"
          aria-label={t('switchFrom', { name: customer.name })}
        >
          <span className="truncate">{customer.name}</span>
          <ChevronsUpDown aria-hidden className="h-4 w-4 shrink-0 text-muted-foreground" />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="start" className="max-w-80">
        <DropdownMenuLabel className="whitespace-normal text-xs font-normal">
          {t('switchHint')}
        </DropdownMenuLabel>
        {customers.map(({ ulid, name }) => (
          <DropdownMenuItem
            key={ulid}
            className="min-h-11 whitespace-normal"
            onSelect={() => {
              if (ulid === customer.ulid) return;
              chooseCustomer(ulid);
              void navigate('/home');
            }}
          >
            <span className="flex-1">{name}</span>
            {ulid === customer.ulid && <Check aria-hidden className="h-4 w-4" />}
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
