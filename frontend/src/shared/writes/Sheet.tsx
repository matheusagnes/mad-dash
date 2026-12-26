/** A dialog of the browser itself, because the embed has no other. */
import { type ReactNode, useId, useLayoutEffect, useRef } from 'react';
import { useTranslation } from 'react-i18next';

interface Props {
  title: string;
  hint?: string;
  children: ReactNode;
  foot?: ReactNode;
  /** Something is being saved, and closing would hide how it ended. */
  busy?: boolean;
  onClose: () => void;
}

export function Sheet({ title, hint, children, foot, busy = false, onClose }: Props) {
  const { t } = useTranslation('writes');
  const dialog = useRef<HTMLDialogElement>(null);
  const id = useId();
  useLayoutEffect(() => {
    const from = document.activeElement;
    const shown = dialog.current;
    shown?.showModal?.();
    return () => {
      shown?.close?.();
      if (from instanceof HTMLElement) from.focus({ preventScroll: true });
    };
  }, []);

  return (
    <dialog
      ref={dialog}
      className="wr-sheet"
      aria-labelledby={id}
      aria-busy={busy}
      onCancel={(event) => {
        event.preventDefault();
        if (!busy) onClose();
      }}
      // What is typed here is not for the shortcuts of the page.
      onKeyDown={(event) => event.stopPropagation()}
    >
      <div className="wr-sheet-head">
        <h2 id={id}>{title}</h2>
        <button
          type="button"
          className="wr-icon"
          aria-label={t('close')}
          disabled={busy}
          onClick={onClose}
        >
          ×
        </button>
      </div>
      {hint && <p className="wr-hint">{hint}</p>}
      <div className="wr-sheet-body">{children}</div>
      {foot && <div className="wr-sheet-foot">{foot}</div>}
    </dialog>
  );
}
