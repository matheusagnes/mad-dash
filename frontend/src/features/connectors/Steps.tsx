import { useTranslation } from 'react-i18next';

/** What to do at a service first. The texts are a list in the translations, or nothing. */
export function Steps({ of, docs = '' }: { of: unknown; docs?: string }) {
  const { t } = useTranslation('connectors');
  if (!Array.isArray(of) || of.length === 0) return null;
  return (
    <>
      <ol className="flex list-decimal flex-col gap-2 pl-5 text-sm">
        {(of as string[]).map((step) => (
          <li key={step}>{step}</li>
        ))}
      </ol>
      {docs !== '' && (
        <a
          href={docs}
          target="_blank"
          rel="noopener noreferrer"
          className="self-start text-sm underline"
        >
          {t('documentation')}
        </a>
      )}
    </>
  );
}
