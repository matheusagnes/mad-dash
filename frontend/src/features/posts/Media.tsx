import { Film } from 'lucide-react';
import { useEffect, useState } from 'react';
import { cn } from '@/lib/cn';
import { getBlob } from '@/lib/http';
import { contentOf, type MediaFile } from './api';

/** The address of a file for as long as somebody looks at it. */
function useContent(file: string, enabled: boolean): string | null {
  const [address, setAddress] = useState<string | null>(null);
  useEffect(() => {
    if (!enabled) return;
    let isGone = false;
    let made = '';
    getBlob(contentOf(file))
      .then((blob) => {
        if (isGone) return;
        made = URL.createObjectURL(blob);
        setAddress(made);
      })
      .catch(() => undefined); // its name is there
    return () => {
      isGone = true;
      if (made) URL.revokeObjectURL(made);
      setAddress(null);
    };
  }, [file, enabled]);
  return address;
}

export function Media({
  file,
  alt,
  className,
  plays = false,
}: {
  file: MediaFile;
  alt: string;
  className?: string;
  plays?: boolean;
}) {
  // A video is large: it only comes to whoever asks to see it.
  const [isAsked, setAsked] = useState(false);
  const address = useContent(file.ulid, file.kind === 'image' || isAsked);
  if (file.kind === 'image' && address) {
    return <img src={address} alt={alt || file.name} className={cn('object-cover', className)} />;
  }
  if (address) {
    return <video src={address} controls aria-label={file.name} className={className} />;
  }
  const waiting = cn('flex items-center justify-center bg-muted text-muted-foreground', className);
  if (file.kind === 'video' && plays) {
    return (
      <button
        type="button"
        className={cn(
          waiting,
          'focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring',
        )}
        aria-label={file.name}
        onClick={() => setAsked(true)}
      >
        <Film aria-hidden className="h-6 w-6" />
      </button>
    );
  }
  return (
    <span role="img" aria-label={file.name} className={waiting}>
      {file.kind === 'video' && <Film aria-hidden className="h-5 w-5" />}
    </span>
  );
}
