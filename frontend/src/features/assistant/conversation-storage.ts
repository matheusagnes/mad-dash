/**
 * Where the assistant remembers WHICH thread the tab is on.
 *
 * sessionStorage, never localStorage — same call as the auth token
 * (features/auth/session-store.ts): the pointer is only meaningful while the
 * session that can read the thread is alive, and a per-tab scope means two
 * tabs can hold two different conversations at once.
 *
 * Only the id is stored. The messages are refetched from the server, so a
 * stale or foreign id costs one 404 and is then dropped.
 */
const CONVERSATION_STORAGE_KEY = 'md.assistant.conversation';

export function readStoredConversationId(): string | null {
  try {
    const id = sessionStorage.getItem(CONVERSATION_STORAGE_KEY);
    return id !== null && id !== '' ? id : null;
  } catch {
    return null; // storage unavailable (private mode / sandboxed iframe)
  }
}

export function storeConversationId(id: string): void {
  try {
    sessionStorage.setItem(CONVERSATION_STORAGE_KEY, id);
  } catch {
    // Memory-only session: the thread still works, it just will not resume.
  }
}

export function clearStoredConversationId(): void {
  try {
    sessionStorage.removeItem(CONVERSATION_STORAGE_KEY);
  } catch {
    // Nothing to clean up when storage is unavailable.
  }
}
