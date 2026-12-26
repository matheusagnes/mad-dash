/**
 * @mad-dash/react/testing — for the tests of a page that embeds a dashboard. Nothing is loaded:
 * an element takes the place of the iframe, and the test says what happens inside.
 *
 *   const madDash = mockMadDash();
 *   render(<MadDashTestProvider mock={madDash}><Report /></MadDashTestProvider>);
 *   await madDash.loaded('01J…');
 *   act(() => madDash.embed('01J…').click({ label: 'SP', values: ['SP'] }));
 */
import { useEffect, useRef, useState, type ReactNode } from 'react';
import type { MadDashDashboardProps } from './MadDashDashboard';
import type { MadDashClick, MadDashFilters } from './protocol';
import { standIn } from './stand-in';

/** One `<MadDashDashboard>` that is on the page. */
export interface MockEmbed {
  /** What the page gives it now. */
  readonly props: MadDashDashboardProps;
  /** The token that the page gave, or that its provider answered. */
  readonly token: string | null;
  click: (point: Partial<MadDashClick>) => void;
  filter: (filters: MadDashFilters) => void;
  navigate: (target: {
    dashboard?: string;
    url?: string;
    params?: Record<string, unknown>;
  }) => void;
  fail: (code: string, message?: string) => void;
}

export interface MadDashMock {
  /** The one of a dashboard. It throws when the page does not show it. */
  embed: (dashboard: string) => MockEmbed;
  /** All of them, in the order that they came. */
  embeds: () => MockEmbed[];
  /** Waits until the page has given a token to the one of a dashboard. */
  loaded: (dashboard: string) => Promise<MockEmbed>;
}

interface Shown extends MockEmbed {
  props: MadDashDashboardProps;
  token: string | null;
}

interface Mock extends MadDashMock {
  shown: Set<Shown>;
  told: (embed: Shown) => void;
}

export function mockMadDash(): MadDashMock {
  const shown = new Set<Shown>();
  const waiting = new Set<{
    dashboard: string;
    found: (embed: MockEmbed) => void;
  }>();
  const find = (dashboard: string) => [...shown].find(({ props }) => props.dashboard === dashboard);
  const mock: Mock = {
    shown,
    told: (embed) => {
      for (const one of waiting) {
        if (one.dashboard !== embed.props.dashboard) continue;
        waiting.delete(one);
        one.found(embed);
      }
    },
    embed: (dashboard) => {
      const embed = find(dashboard);
      if (embed) return embed;
      const others = [...shown].map(({ props }) => props.dashboard).join(', ') || 'none';
      throw new Error(`The page does not show the dashboard ${dashboard}. It shows: ${others}.`);
    },
    embeds: () => [...shown],
    loaded: (dashboard) => {
      const embed = find(dashboard);
      if (embed?.token) return Promise.resolve(embed);
      return new Promise((found) => waiting.add({ dashboard, found }));
    },
  };
  return mock;
}

export function MadDashTestProvider({
  mock = mockMadDash(),
  children,
}: {
  mock?: MadDashMock;
  children: ReactNode;
}) {
  const Context = standIn();
  // The same component in every render, or React would take the element out and put it back.
  const [Embed] = useState(() => (props: MadDashDashboardProps) => (
    <Placeholder mock={mock as Mock} props={props} />
  ));
  return <Context.Provider value={Embed}>{children}</Context.Provider>;
}

function Placeholder({ mock, props }: { mock: Mock; props: MadDashDashboardProps }) {
  const latest = useRef(props);
  latest.current = props;
  const [embed] = useState<Shown>(() => ({
    get props() {
      return latest.current;
    },
    token: null,
    click: (point) =>
      latest.current.onClick?.({
        card: { ulid: '', name: '' },
        label: '',
        values: [],
        ...point,
      }),
    filter: (filters) => latest.current.onFilterChange?.(filters),
    navigate: (target) => latest.current.onNavigate?.(target),
    fail: (code, message = code) => latest.current.onError?.({ code, message }),
  }));

  useEffect(() => {
    mock.shown.add(embed);
    return () => void mock.shown.delete(embed);
  }, [mock, embed]);

  // The page is asked for a token as the real one asks: at first, and for another dashboard.
  const { dashboard } = props;
  const params = JSON.stringify(props.params ?? {});
  useEffect(() => {
    let isGone = false;
    const ask = async () => {
      const { token, params: given } = latest.current;
      try {
        const made =
          typeof token === 'function' ? await token({ dashboard, params: given }) : token;
        const text = typeof made === 'string' ? made : made?.token;
        if (isGone) return;
        if (!text) throw new Error('Token provider returned no token');
        embed.token = text;
        latest.current.onReady?.();
        latest.current.onLoad?.({ name: dashboard });
        mock.told(embed);
      } catch (error) {
        if (!isGone) embed.fail('sdk.token_failed', error instanceof Error ? error.message : '');
      }
    };
    embed.token = null;
    void ask();
    return () => {
      isGone = true;
    };
  }, [mock, embed, dashboard, params]);

  return (
    <div
      role="document"
      aria-label={props.iframeTitle ?? 'mad-dash dashboard'}
      className={props.className}
      data-mad-dash={dashboard}
    />
  );
}
