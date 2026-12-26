/** The page of another site in a dashboard, for the studio, an embed and a public link. */
import { useTranslation } from 'react-i18next';
import './page-card.css';

const HTTPS = /^https:\/\//i;

interface Props {
  title: string;
  url?: string;
  /** The installation does not allow the site, or not any more. */
  closed?: boolean;
}

export function PageCard({ title, url, closed }: Props) {
  const { t } = useTranslation('filters');
  if (closed || !url || !HTTPS.test(url)) {
    return (
      <div className="pgc pgc-empty">
        <span>{t('pageClosed')}</span>
      </div>
    );
  }
  return (
    <div className="pgc">
      <div className="pgc-head">
        <span className="pgc-title">{title || new URL(url).hostname}</span>
        <a href={url} target="_blank" rel="noopener noreferrer">
          {t('pageOpen')}
        </a>
      </div>
      {/* It never goes over the page around it, and is not told which dashboard has it. */}
      <iframe
        src={url}
        title={title || url}
        loading="lazy"
        referrerPolicy="no-referrer"
        sandbox="allow-scripts allow-same-origin allow-forms allow-popups"
      />
    </div>
  );
}
