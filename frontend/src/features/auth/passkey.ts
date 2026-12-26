import type { TFunction } from 'i18next';
import { api } from '@/lib/http';
import type { AuthSession } from './api';
import { authProblem } from './password';

interface Question<Options> {
  /** What the server asked, sealed. It goes back with the answer. */
  question: string;
  options: Options;
}

/** An old browser, or a page without https, has no way to ask. */
export function passkeysWork(): boolean {
  return (
    typeof PublicKeyCredential !== 'undefined' &&
    typeof PublicKeyCredential.parseCreationOptionsFromJSON === 'function'
  );
}

const written = (credential: Credential | null) => {
  if (!(credential instanceof PublicKeyCredential)) throw new DOMException('', 'NotAllowedError');
  return JSON.stringify(credential.toJSON());
};

export async function enterWithPasskey(): Promise<AuthSession> {
  const { question, options } = await api.post<Question<PublicKeyCredentialRequestOptionsJSON>>(
    '/api/v1/auth/passkey/question',
  );
  const credential = await navigator.credentials.get({
    publicKey: PublicKeyCredential.parseRequestOptionsFromJSON(options),
  });
  return api.post('/api/v1/auth/passkey', { question, credential: written(credential) });
}

export async function addPasskey({
  name,
  ...proof
}: {
  name: string;
  currentPassword?: string;
  code?: string;
}): Promise<void> {
  const { question, options } = await api.post<Question<PublicKeyCredentialCreationOptionsJSON>>(
    '/api/v1/me/passkeys/question',
    proof,
  );
  const credential = await navigator.credentials.create({
    publicKey: PublicKeyCredential.parseCreationOptionsFromJSON(options),
  });
  await api.post('/api/v1/me/passkeys', { name, question, credential: written(credential) });
}

/** What went wrong with the device or with the server. */
export function passkeyProblem(error: unknown, t: TFunction): string {
  // The browser says the same for giving up, taking too long and having no passkey of here.
  if (error instanceof DOMException) {
    return t(`account:passkeys.${error.name === 'InvalidStateError' ? 'already' : 'stopped'}`);
  }
  return authProblem(error, t);
}
