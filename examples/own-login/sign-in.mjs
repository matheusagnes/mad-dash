import { createHmac, randomUUID } from 'node:crypto';

const part = (value) => Buffer.from(JSON.stringify(value)).toString('base64url');

/**
 * What this server says of a person of its own. `kid` is the code of the system in mad-dash, and
 * `aud` where the person goes in: 'embed' for a page of ours, 'studio' for the studio.
 */
export function signIn(person, { kid, secret, aud = 'embed', now = Date.now() }) {
  const iat = Math.floor(now / 1000);
  const claims = {
    aud,
    jti: randomUUID(),
    iat,
    exp: iat + 60,
    email: person.email,
    name: person.name,
    ...(person.customer ? { customer: person.customer } : {}),
    ...(aud === 'embed' ? { can: person.can } : {}),
  };
  const signed = `${part({ alg: 'HS256', typ: 'JWT', kid })}.${part(claims)}`;
  return `${signed}.${createHmac('sha256', secret).update(signed).digest('base64url')}`;
}
