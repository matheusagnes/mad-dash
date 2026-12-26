import assert from 'node:assert/strict';
import { createHmac } from 'node:crypto';
import { test } from 'node:test';
import { signIn } from './sign-in.mjs';

const terms = { kid: '01k', secret: 's3cret', now: 1_800_000_000_000 };
const pia = { email: 'pia@example.com', name: 'Pia', customer: 'K1', can: ['browse'] };
const read = (jwt) =>
  jwt
    .split('.')
    .slice(0, 2)
    .map((one) => JSON.parse(Buffer.from(one, 'base64url')));

test('says who it is for a minute, once', () => {
  const jwt = signIn(pia, terms);
  const [head, claims] = read(jwt);
  assert.deepEqual(head, { alg: 'HS256', typ: 'JWT', kid: '01k' });
  const { jti, ...said } = claims;
  assert.deepEqual(said, {
    aud: 'embed',
    iat: 1_800_000_000,
    exp: 1_800_000_060,
    email: 'pia@example.com',
    name: 'Pia',
    customer: 'K1',
    can: ['browse'],
  });
  assert.notEqual(jti, read(signIn(pia, terms))[1].jti);
  const [body, claim, signature] = jwt.split('.');
  const wanted = createHmac('sha256', 's3cret').update(`${body}.${claim}`).digest('base64url');
  assert.equal(signature, wanted);
});

test('a word for the studio says nothing of a page', () => {
  const [, claims] = read(signIn(pia, { ...terms, aud: 'studio' }));
  assert.equal(claims.aud, 'studio');
  assert.equal('can' in claims, false);
});
