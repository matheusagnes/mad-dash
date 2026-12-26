/** Who answers for a saved model or widget, and the way to its history. */
import { useQueryClient } from '@tanstack/react-query';
import { History, Library, UserRound } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { useSessionStore } from '@/features/auth/session-store';
import { memberKeys, useMembers } from '@/features/organization/queries';
import { useUpdateDataset } from '@/features/datasets/queries';
import { useUpdateWidget, useWidget } from '@/features/widgets/queries';
import type { Widget } from '@/features/widgets/types';
import { Button } from '@/shared/ui/button';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuLabel,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuTrigger,
} from '@/shared/ui/dropdown-menu';
import { toast } from '@/shared/ui/sonner';
import type { Owner } from './types';

export function HistoryLink({ to }: { to: string }) {
  const { t } = useTranslation('history');
  return (
    <Button variant="ghost" size="sm" asChild>
      <Link to={`${to}/versions`}>
        <History aria-hidden className="h-4 w-4" />
        {t('open')}
      </Link>
    </Button>
  );
}

/** Mounted when the menu opens: most people never change an owner. */
function Members() {
  const members = useMembers();
  return (members.data ?? []).map((member) => (
    <DropdownMenuRadioItem key={member.ulid} value={member.ulid}>
      {member.name}
    </DropdownMenuRadioItem>
  ));
}

export function OwnerMenu({
  owner,
  onChange,
}: {
  owner: Owner | null | undefined;
  onChange: (ulid: string | null, owner: Owner | null) => void;
}) {
  const { t } = useTranslation('history');
  const queries = useQueryClient();
  // Whoever tries the demonstration is alone in it.
  if (useSessionStore((state) => state.user?.demo)) return null;
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button
          variant="ghost"
          size="sm"
          className="max-w-48"
          aria-label={t('owner.change', { name: owner?.name ?? t('owner.nobody') })}
        >
          <UserRound aria-hidden className="h-4 w-4 shrink-0" />
          <span className="truncate">{owner?.name ?? t('owner.nobody')}</span>
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="max-h-80 overflow-y-auto">
        <DropdownMenuLabel>{t('owner.title')}</DropdownMenuLabel>
        <DropdownMenuRadioGroup
          value={owner?.ulid ?? ''}
          onValueChange={(ulid) =>
            onChange(
              ulid || null,
              queries.getQueryData<Owner[]>(memberKeys.all)?.find((one) => one.ulid === ulid) ??
                null,
            )
          }
        >
          <DropdownMenuRadioItem value="">{t('owner.nobody')}</DropdownMenuRadioItem>
          <Members />
        </DropdownMenuRadioGroup>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

function useOwnerToasts() {
  const { t } = useTranslation('history');
  return {
    onSuccess: () => void toast.success(t('owner.saved')),
    onError: () => void toast.error(t('owner.failed')),
  };
}

export function ModelMenu({ ulid, owner }: { ulid: string; owner: Owner | null | undefined }) {
  const { mutate } = useUpdateDataset(ulid);
  const toasts = useOwnerToasts();
  return (
    <>
      <OwnerMenu owner={owner} onChange={(ownerUlid) => mutate({ ownerUlid }, toasts)} />
      <HistoryLink to={`/models/${ulid}`} />
    </>
  );
}

/** Takes a widget out of the only dashboard that it was for: others can use it too. */
function LibraryButton({ widget }: { widget: Widget }) {
  const { t } = useTranslation('history');
  const { mutate, isPending } = useUpdateWidget(widget.ulid);
  if (!widget.dashboard) return null;
  return (
    <Button
      variant="ghost"
      size="sm"
      disabled={isPending}
      title={t('library.hint', { name: widget.dashboard.name })}
      onClick={() =>
        mutate(
          { dashboardUlid: null },
          {
            onSuccess: () => void toast.success(t('library.done')),
            onError: () => void toast.error(t('library.failed')),
          },
        )
      }
    >
      <Library aria-hidden className="h-4 w-4" />
      {t('library.action')}
    </Button>
  );
}

export function WidgetMenu({ ulid }: { ulid: string }) {
  const { data } = useWidget(ulid);
  const { mutate } = useUpdateWidget(ulid);
  const toasts = useOwnerToasts();
  return (
    <>
      {data && <LibraryButton widget={data} />}
      <OwnerMenu owner={data?.owner} onChange={(ownerUlid) => mutate({ ownerUlid }, toasts)} />
      <HistoryLink to={`/widgets/${ulid}`} />
    </>
  );
}
