/**
 * The card menu's governance entries: pin/unpin (editor+) and verify/unverify
 * (admin+).
 *
 * They live in the ⋯ menu rather than on the card face on purpose — the star is
 * the one gesture that deserves permanent chrome, and stacking three icons on
 * every card would make the grid unreadable. Roles hide what the caller cannot
 * do; the server enforces the same rule, so hiding only spares a certain 403.
 *
 * Rendered as fragments so a page drops them into its existing
 * DropdownMenuContent, exactly like MoveToCollectionItems.
 */
import { BadgeCheck, Pin, PinOff, ShieldOff } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { useCurrentRole } from '@/features/organizations/queries';
import { ApiError } from '@/lib/http';
import { DropdownMenuItem } from '@/shared/ui/dropdown-menu';
import { toast } from '@/shared/ui/sonner';
import { useSetPinned, useSetVerified } from '../queries';
import { VERIFIABLE_SUBJECTS, type GovernanceSubject, type Verification } from '../types';

export function GovernanceMenuItems({
  type,
  ulid,
  pinned,
  verification,
  collectionUlid,
}: {
  type: GovernanceSubject;
  ulid: string;
  pinned: boolean;
  verification?: Verification | null;
  /** Pin scope: a folder ulid, or absent/null for the home page. */
  collectionUlid?: string | null;
}) {
  const { t } = useTranslation('governance');
  const { role, isAdmin } = useCurrentRole();
  const setPinned = useSetPinned();
  const setVerified = useSetVerified();

  const canPin = role !== null && role !== 'viewer';
  const canVerify = isAdmin && VERIFIABLE_SUBJECTS.includes(type);
  const verified = verification?.state === 'verified';

  const report = (error: unknown) =>
    toast.error(error instanceof ApiError ? error.message : String(error));

  if (!canPin && !canVerify) return null;

  return (
    <>
      {canPin && (
        <DropdownMenuItem
          onSelect={() =>
            setPinned.mutate(
              { type, ulid, pinned: !pinned, collectionUlid },
              {
                onError: report,
                onSuccess: () => toast.success(t(pinned ? 'pin.removed' : 'pin.added')),
              },
            )
          }
        >
          {pinned ? (
            <PinOff aria-hidden className="h-4 w-4" />
          ) : (
            <Pin aria-hidden className="h-4 w-4" />
          )}
          {pinned ? t('pin.remove') : t(collectionUlid ? 'pin.addToCollection' : 'pin.add')}
        </DropdownMenuItem>
      )}

      {canVerify && (
        <DropdownMenuItem
          onSelect={() =>
            setVerified.mutate(
              { type, ulid, verified: !verified },
              {
                onError: report,
                onSuccess: () => toast.success(t(verified ? 'verified.removed' : 'verified.added')),
              },
            )
          }
        >
          {verified ? (
            <ShieldOff aria-hidden className="h-4 w-4" />
          ) : (
            <BadgeCheck aria-hidden className="h-4 w-4" />
          )}
          {/* A stale badge is re-affirmed with the same action — there is no
              separate "renew", because renewing IS verifying again. */}
          {verified ? t('verified.remove') : t(verification ? 'verified.renew' : 'verified.add')}
        </DropdownMenuItem>
      )}
    </>
  );
}
