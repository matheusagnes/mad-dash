/** The iframe that both components put on the page. EmbedHost does the talking. */
import {
  useContext,
  useEffect,
  useRef,
  useState,
  type CSSProperties,
} from "react";
import {
  EmbedHost,
  embedUrl,
  type EmbedOptions,
  type HostOptions,
} from "./host";
import { standIn } from "./stand-in";

export type EmbeddedProps = EmbedOptions & {
  autoResize?: boolean;
  minHeight?: number;
  className?: string;
  style?: CSSProperties;
  iframeTitle?: string;
  sandbox?: string;
};

export function Embedded(props: EmbeddedProps) {
  // Only the tests of a page have one.
  const StandIn = useContext(standIn());
  return StandIn ? <StandIn {...props} /> : <Frame {...props} />;
}

function Frame({
  autoResize = true,
  minHeight = 480,
  className,
  style,
  iframeTitle = "mad-dash dashboard",
  sandbox = "allow-scripts allow-same-origin allow-popups allow-forms allow-downloads",
  ...given
}: EmbeddedProps) {
  const frame = useRef<HTMLIFrameElement | null>(null);
  const host = useRef<EmbedHost | null>(null);
  const [height, setHeight] = useState<number | null>(null);
  // Only once somebody listens, or a page that came ready from the server would miss the first
  // message of the iframe.
  const [src, setSrc] = useState<string | undefined>(undefined);
  const options: HostOptions = { ...given, onHeight: setHeight };
  const latest = useRef(options);
  latest.current = options;

  useEffect(() => {
    const own = new EmbedHost(() => frame.current, latest.current);
    host.current = own;
    own.connect();
    return () => {
      own.disconnect();
      host.current = null;
    };
  }, []);

  useEffect(() => {
    setHeight(null);
    setSrc(embedUrl(given.baseUrl));
  }, [given.baseUrl]);

  // After each render: it sends only what is different.
  useEffect(() => host.current?.update(latest.current));

  return (
    <iframe
      ref={frame}
      src={src}
      title={iframeTitle}
      className={className}
      sandbox={sandbox}
      style={{
        display: "block",
        width: "100%",
        border: 0,
        height:
          autoResize && height !== null
            ? Math.max(height, minHeight)
            : minHeight,
        ...style,
      }}
    />
  );
}
