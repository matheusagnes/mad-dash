'use strict';

/** The address of the installation, without what people paste after it. */
const base = (bundle) => {
  const url = new URL(bundle.authData.url);
  if (url.protocol !== 'https:' && url.hostname !== 'localhost') {
    throw new Error('The address of mad-dash begins with https://.');
  }

  return `${url.origin}${url.pathname.replace(/\/+$/, '')}/api/v1`;
};

const call = async (z, bundle, method, path, { body, params } = {}) => {
  const response = await z.request({
    method,
    url: base(bundle) + path,
    headers: { Authorization: `Bearer ${bundle.authData.key}`, Accept: 'application/json' },
    body,
    params,
    skipThrowForStatus: true,
  });
  if (response.status >= 400) refuse(z, response);

  return response.data;
};

const refuse = (z, response) => {
  const { code, message } = response.data?.error ?? {};
  if (response.status === 429) {
    throw new z.errors.ThrottledError(message ?? 'Too many requests.', Number(response.getHeader('retry-after')) || 60);
  }
  if (response.status === 401) throw new z.errors.RefreshAuthError(message);
  throw new z.errors.Error(message ?? `mad-dash answered ${response.status}.`, code, response.status);
};

module.exports = { base, call };
