import { z } from 'zod';

export const recoveryStatus = z.object({
  state: z.enum(['not_configured', 'unknown', 'recent', 'stale']),
  createdAt: z.iso.datetime().nullable(),
  checkedAt: z.iso.datetime().nullable(),
  maxAgeHours: z.number().int().positive().nullable(),
  drill: z.object({
    state: z.enum(['unknown', 'passed', 'stale', 'failed']),
    finishedAt: z.iso.datetime().nullable(),
    maxAgeHours: z.number().int().positive().nullable(),
  }),
});
export type RecoverySnapshot = z.infer<typeof recoveryStatus>;
