/** <MadDashTimeline /> — the events of a timeline of mad-dash in an iframe. */
import { Embedded } from "./Embedded";
import type { MadDashDashboardProps } from "./MadDashDashboard";
import type { MadDashTimelineTokenProvider } from "./token";

/** A timeline has no filters, no clicks and no links, so it takes less than a dashboard. */
export interface MadDashTimelineProps extends Pick<
  MadDashDashboardProps,
  | "baseUrl"
  | "theme"
  | "locale"
  | "onReady"
  | "onLoad"
  | "onError"
  | "autoResize"
  | "minHeight"
  | "className"
  | "style"
  | "iframeTitle"
  | "sandbox"
> {
  /** ULID of the timeline to show. */
  timeline: string;
  /**
   * What your server got from `POST /api/v1/timelines/{ulid}/embed-token`, or a function that asks
   * it for one, called again before each one ends.
   */
  token: string | MadDashTimelineTokenProvider;
}

export function MadDashTimeline({
  iframeTitle = "mad-dash timeline",
  ...props
}: MadDashTimelineProps) {
  return <Embedded {...props} iframeTitle={iframeTitle} />;
}
