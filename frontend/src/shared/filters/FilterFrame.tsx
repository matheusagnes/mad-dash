/** The filters of a dashboard behind a button: a drawer at the side, or a button that stays in sight. */
import { type ReactNode, useId, useRef } from 'react';
import { useTranslation } from 'react-i18next';

interface Props {
  place: 'side' | 'floating';
  /** How many have a value. */
  active: number;
  children: ReactNode;
}

export function FilterFrame({ place, active, children }: Props) {
  const { t } = useTranslation('filters');
  const title = useId();
  const panel = useRef<HTMLDialogElement>(null);
  const close = () => panel.current?.close();

  return (
    <div className={`mdf-frame mdf-frame-${place}`}>
      <button
        type="button"
        className="mdf-open"
        aria-haspopup="dialog"
        onClick={() => panel.current?.showModal()}
      >
        <svg viewBox="0 0 24 24" aria-hidden="true">
          <path d="M4 6h16M7 12h10M10 18h4" />
        </svg>
        {t('filters')}
        {active > 0 && <span className="mdf-count">{t('active', { count: active })}</span>}
      </button>
      <dialog
        ref={panel}
        className="mdf-drawer"
        aria-labelledby={title}
        // A click outside of what is in it is on the dialog itself.
        onClick={(event) => event.target === event.currentTarget && close()}
      >
        <div className="mdf-drawer-body">
          <div className="mdf-drawer-head">
            <h2 id={title}>{t('filters')}</h2>
            <button type="button" className="mdf-link" onClick={close}>
              {t('close')}
            </button>
          </div>
          {children}
        </div>
      </dialog>
    </div>
  );
}
