/**
 * Frontend mirror of the governance contract (App\Services\Governance).
 *
 * Four domains can be starred and pinned; two of them can additionally carry a
 * verification badge. Every list payload already embeds `favorite` / `pinned` /
 * `verification` — the state travels WITH the list, so no card ever fetches
 * its own star.
 */
import type { CollectionRef } from '@/features/collections/types';

export const GOVERNANCE_SUBJECTS = ['dashboard', 'widget', 'dataset', 'collection'] as const;
export type GovernanceSubject = (typeof GOVERNANCE_SUBJECTS)[number];

/** Subjects that can carry a badge (a widget is a cell, a folder is not a claim). */
export const VERIFIABLE_SUBJECTS: readonly GovernanceSubject[] = ['dashboard', 'dataset'];

/**
 * `verified` = reviewed and nothing changed since.
 * `stale`    = reviewed, then the content moved. The badge does NOT disappear:
 *              it says when it was verified and that it changed, because a
 *              badge that vanishes teaches nobody anything.
 */
export type VerificationState = 'verified' | 'stale';

/** Why a badge expired. A machine token the UI turns into copy. */
export type VerificationReason = 'dashboard_published' | 'model_changed';

export interface Verification {
  state: VerificationState;
  verifiedAt: string | null;
  /** Present when the server loaded the verifier (lists load it once). */
  verifiedBy: string | null;
  note: string | null;
  staleSince: string | null;
  reason: VerificationReason | string | null;
}

/** The two flags every governable payload carries. */
export interface GovernanceState {
  favorite: boolean;
  pinned: boolean;
}

/** The uniform card the favorites / pinned / recents sections render. */
export interface GovernanceCard extends GovernanceState {
  type: GovernanceSubject;
  ulid: string;
  name: string;
  description: string | null;
  collection: CollectionRef | null;
  verification: Verification | null;
  extra: Record<string, unknown>;
  /** Recents only: when this user last opened it. */
  lastSeenAt?: string | null;
}

export interface GovernanceHome {
  pinned: GovernanceCard[];
  favorites: GovernanceCard[];
  recents: GovernanceCard[];
  /** Where the organization begins, for who may open it. */
  dashboard?: string;
}

export type VerificationAction = 'verified' | 'unverified' | 'expired';

export interface VerificationEvent {
  action: VerificationAction;
  reason: VerificationReason | string | null;
  note: string | null;
  actor: string | null;
  occurredAt: string | null;
}

export interface VerificationDetail {
  verification: Verification | null;
  events: VerificationEvent[];
}

/** Where a card's title takes you — the surface a user actually wants. */
export function hrefForSubject(type: GovernanceSubject, ulid: string): string {
  switch (type) {
    case 'dashboard':
      return `/dashboards/${ulid}`;
    case 'widget':
      return `/widgets/${ulid}/edit`;
    case 'dataset':
      return `/models/${ulid}`;
    case 'collection':
      return `/collections/${ulid}`;
  }
}

/** True while the badge still asserts something. */
export function isVerified(verification: Verification | null | undefined): boolean {
  return verification?.state === 'verified';
}
