/** Reuse this broker behind your application's authenticated session. */
export async function mintCustomerToken({ apiUrl, apiToken, dashboard, parameter }, customer, fetcher = fetch) {
  if (!customer || typeof customer.id !== 'string' || !customer.id || typeof customer.subject !== 'string') {
    throw new Error('Authenticated customer required');
  }
  if (!/^[0-9a-z]{26}$/i.test(dashboard) || !/^[A-Za-z_][A-Za-z0-9_]*$/.test(parameter)) {
    throw new Error('Invalid server configuration');
  }
  const response = await fetcher(`${apiUrl.replace(/\/+$/, '')}/api/v1/dashboards/${dashboard}/embed-token`, {
    method: 'POST',
    redirect: 'error',
    signal: AbortSignal.timeout(10_000),
    headers: { Authorization: `Bearer ${apiToken}`, 'Content-Type': 'application/json', Accept: 'application/json' },
    body: JSON.stringify({ ttl: 300, subject: customer.subject, params: { [parameter]: customer.id }, allow: [], latest: false }),
  });
  if (!response.ok) throw new Error('Could not create analytics session');
  const { data } = await response.json();
  if (typeof data?.token !== 'string' || !Number.isFinite(data.expiresIn) || data.expiresIn <= 0) {
    throw new Error('Invalid analytics session response');
  }
  // Project the response: never return upstream diagnostics or credentials.
  return { token: data.token, expiresIn: data.expiresIn };
}
