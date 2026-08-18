import { api } from '@/lib/http';
import type { AccessPayload, AccessState, AccessSubject } from './types';

/** The subject kind IS the path segment — see routes/api/{datasources,collections}.php. */
const path = (subject: AccessSubject, ulid: string) => `/api/v1/${subject}/${ulid}/access`;

export const accessApi = {
  get: (subject: AccessSubject, ulid: string) => api.get<AccessState>(path(subject, ulid)),

  update: (subject: AccessSubject, ulid: string, payload: AccessPayload) =>
    api.put<AccessState>(path(subject, ulid), payload),
};
