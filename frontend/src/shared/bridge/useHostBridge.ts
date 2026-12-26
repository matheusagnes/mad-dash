// Shared host bridge — React glue (handshake, origin lock, resize reporting).
//
// Only the page that has the iframe is heard, and the browser only lets allowed sites have it
// (frame-ancestors, in backend/studio). A window that opened this one, or that found it some
// other way, is nobody.

import { useCallback, useEffect, useRef, useState } from 'react';
import {
  type HostEnter,
  type HostFilters,
  type HostHooksMessage,
  type HostInit,
  type HostTheme,
  type HostToken,
  type OutboundInput,
  parseInbound,
  send as bridgeSend,
} from './protocol';

export interface HostBridgeHandlers {
  onInit?: (m: HostInit, origin: string) => void;
  onTheme?: (m: HostTheme) => void;
  onToken?: (m: HostToken) => void;
  onFilters?: (m: HostFilters) => void;
  onHooks?: (m: HostHooksMessage) => void;
  onEnter?: (m: HostEnter) => void;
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
}

export function useHostBridge({ handlers, capabilities }: UseHostBridgeOptions): HostBridge {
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
    function onMessage(e: MessageEvent) {
      if (window.parent === window || e.source !== window.parent) return;
      if (hostOriginRef.current !== null && e.origin !== hostOriginRef.current) return;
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
          h.onInit?.(msg, e.origin);
          break;
        case 'host:theme':
          h.onTheme?.(msg);
          break;
        case 'host:token':
          h.onToken?.(msg);
          break;
        case 'host:filters':
          h.onFilters?.(msg);
          break;
        case 'host:hooks':
          h.onHooks?.(msg);
          break;
        case 'host:enter':
          setReady(true);
          h.onEnter?.(msg);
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

  // Report content height to the host (coalesced via rAF). The document itself is as high as the
  // iframe, so it is what is inside that tells.
  useEffect(() => {
    const root = document.getElementById('embed-root');
    if (root === null || typeof ResizeObserver === 'undefined') return;
    let frame = 0;
    let last = -1;
    const ro = new ResizeObserver(() => {
      cancelAnimationFrame(frame);
      frame = requestAnimationFrame(() => {
        const height = Math.ceil(root.getBoundingClientRect().height);
        if (height === last) return;
        last = height;
        bridgeSend({ type: 'embed:resize', height }, hostOriginRef.current ?? '*');
      });
    });
    ro.observe(root);
    return () => {
      cancelAnimationFrame(frame);
      ro.disconnect();
    };
  }, []);

  return { send, hostOrigin, ready };
}
