// Shared host bridge — React glue (handshake, origin lock, resize reporting).
//
// Parameterized over `capabilities` + `allowedOrigins` so any entry can share
// the exact handshake/origin-lock logic and differ only in what it announces
// and which origins it trusts.

import { useCallback, useEffect, useRef, useState } from 'react';
import {
  type HostInit,
  type HostTheme,
  type HostToken,
  type OutboundInput,
  parseInbound,
  send as bridgeSend,
} from './protocol';
import { isAllowedOrigin } from './origin';

export interface HostBridgeHandlers {
  onInit?: (m: HostInit) => void;
  onTheme?: (m: HostTheme) => void;
  onToken?: (m: HostToken) => void;
}

export interface HostBridge {
  /** Send an outbound message to the locked host origin. */
  send: (msg: OutboundInput) => void;
  /** The host origin captured from the first valid inbound message. */
  hostOrigin: string | null;
  /** True once host:init has been received. */
  ready: boolean;
}

export interface UseHostBridgeOptions {
  handlers: HostBridgeHandlers;
  /** Announced in embed:ready (broadcast to '*'); no secret. */
  capabilities: string[];
  /** Resolved allowlist; empty (dev only) accepts any origin with a warning. */
  allowedOrigins: string[];
}

export function useHostBridge({ handlers, capabilities, allowedOrigins }: UseHostBridgeOptions): HostBridge {
  const handlersRef = useRef(handlers);
  handlersRef.current = handlers;

  const hostOriginRef = useRef<string | null>(null);
  const [hostOrigin, setHostOrigin] = useState<string | null>(null);
  const [ready, setReady] = useState(false);

  const send = useCallback((msg: OutboundInput) => {
    // After the handshake every message targets the locked host origin.
    bridgeSend(msg, hostOriginRef.current ?? '*');
  }, []);

  useEffect(() => {
    if (allowedOrigins.length === 0) {
      console.warn(
        '[bridge] allowlist is empty — accepting any postMessage origin. Set it before shipping.',
      );
    }

    function onMessage(e: MessageEvent) {
      if (!isAllowedOrigin(e.origin, allowedOrigins)) {
        console.warn('[bridge] dropped message from disallowed origin:', e.origin);
        return;
      }
      const msg = parseInbound(e.data);
      if (!msg) return;

      // Lock the host origin on the first valid inbound message.
      if (hostOriginRef.current === null) {
        hostOriginRef.current = e.origin;
        setHostOrigin(e.origin);
      }

      const h = handlersRef.current;
      switch (msg.type) {
        case 'host:init':
          setReady(true);
          h.onInit?.(msg);
          break;
        case 'host:theme':
          h.onTheme?.(msg);
          break;
        case 'host:token':
          h.onToken?.(msg);
          break;
      }
    }

    window.addEventListener('message', onMessage);

    // Announce readiness. embed:ready carries no secret, so the initial
    // broadcast to '*' is safe; everything after targets the locked origin.
    bridgeSend({ type: 'embed:ready', capabilities }, '*');

    return () => window.removeEventListener('message', onMessage);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  // Report content height to the host (coalesced via rAF).
  useEffect(() => {
    if (typeof ResizeObserver === 'undefined') return;
    let frame = 0;
    let last = -1;
    const ro = new ResizeObserver(() => {
      cancelAnimationFrame(frame);
      frame = requestAnimationFrame(() => {
        const height = Math.ceil(document.documentElement.scrollHeight);
        if (height === last) return;
        last = height;
        bridgeSend({ type: 'embed:resize', height }, hostOriginRef.current ?? '*');
      });
    });
    ro.observe(document.documentElement);
    return () => {
      cancelAnimationFrame(frame);
      ro.disconnect();
    };
  }, []);

  return { send, hostOrigin, ready };
}
