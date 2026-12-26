import { render } from "@testing-library/react";
import { expect, it, vi } from "vitest";
import {
  MadDashTimeline,
  useMadDashToken,
  type MadDashTimelineTokenContext,
} from "../src";
import { MadDashTestProvider, mockMadDash } from "../src/testing";
import { EMBED_BASE, harness } from "./harness";

const ready = { v: 1, type: "embed:ready", capabilities: [] };

it("asks for a token of the timeline, and tells the iframe only which one it is", async () => {
  const token = vi.fn(async () => ({ token: "made-here", expiresIn: 600 }));
  const { container, rerender } = render(
    <MadDashTimeline baseUrl={EMBED_BASE} timeline="T1" token={token} />,
  );
  const embed = harness(container);
  expect(embed.iframe.title).toBe("mad-dash timeline");
  expect(embed.iframe.src).not.toContain("T1");
  await embed.fromEmbed(ready);
  expect(token).toHaveBeenCalledWith({ timeline: "T1" });
  expect(embed.ofType("host:init")[0]?.session).toEqual({
    apiBase: `${EMBED_BASE}/api/embed/v1`,
    timelineUlid: "T1",
    token: "made-here",
    ttl: 600,
  });

  rerender(
    <MadDashTimeline baseUrl={EMBED_BASE} timeline="T2" token={token} />,
  );
  await vi.waitFor(() =>
    expect(token).toHaveBeenLastCalledWith({ timeline: "T2" }),
  );
  await vi.waitFor(() =>
    expect(embed.ofType("host:init")[1]?.session).toMatchObject({
      timelineUlid: "T2",
    }),
  );
});

function History({
  ask,
}: {
  ask: (about: MadDashTimelineTokenContext) => Promise<string>;
}) {
  const token = useMadDashToken<MadDashTimelineTokenContext>(ask);
  return <MadDashTimeline baseUrl={EMBED_BASE} timeline="T1" token={token} />;
}

it("has a stand-in for the tests of a page", async () => {
  const madDash = mockMadDash();
  const ask = vi.fn(async () => "made-here");
  render(
    <MadDashTestProvider mock={madDash}>
      <History ask={ask} />
    </MadDashTestProvider>,
  );
  expect((await madDash.loaded("T1")).token).toBe("made-here");
  expect(ask).toHaveBeenCalledWith({ timeline: "T1" });
});
