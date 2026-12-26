import { act, render, screen } from '@testing-library/react';
import { useState } from 'react';
import { describe, expect, it, vi } from 'vitest';
import { MadDashDashboard } from '../src';
import { MadDashTestProvider, mockMadDash } from '../src/testing';

function Report({ ask }: { ask: () => Promise<string> }) {
  const [place, setPlace] = useState('nowhere');
  return (
    <>
      <p>{place}</p>
      <MadDashDashboard
        baseUrl="https://dash.example.com"
        dashboard="sales"
        token={ask}
        hooks={{ clicks: 'only' }}
        iframeTitle="Sales"
        onClick={({ label }) => setPlace(label)}
        onError={({ code }) => setPlace(code)}
      />
    </>
  );
}

describe('the test provider', () => {
  it('asks the page for a token, and tells it what happens, without an iframe', async () => {
    const madDash = mockMadDash();
    const ask = vi.fn(async () => 'made-here');
    const { container } = render(
      <MadDashTestProvider mock={madDash}>
        <Report ask={ask} />
      </MadDashTestProvider>,
    );
    const embed = await madDash.loaded('sales');
    expect(container.querySelector('iframe')).toBeNull();
    expect(ask).toHaveBeenCalledWith({ dashboard: 'sales', params: undefined });
    expect(embed.token).toBe('made-here');
    expect(embed.props.hooks).toEqual({ clicks: 'only' });

    act(() => embed.click({ label: 'SP', values: ['SP'] }));
    expect(screen.getByText('SP')).toBeTruthy();
    expect(ask).toHaveBeenCalledTimes(1);
    act(() => madDash.embed('sales').fail('embed.token_expired'));
    expect(screen.getByText('embed.token_expired')).toBeTruthy();
    expect(() => madDash.embed('costs')).toThrow('It shows: sales.');
  });

  it('says it when the token fails, and forgets who left', async () => {
    const madDash = mockMadDash();
    const { unmount } = render(
      <MadDashTestProvider mock={madDash}>
        <Report ask={() => Promise.reject(new Error('no'))} />
      </MadDashTestProvider>,
    );
    expect(await screen.findByText('sdk.token_failed')).toBeTruthy();
    unmount();
    expect(madDash.embeds()).toEqual([]);
  });
});
