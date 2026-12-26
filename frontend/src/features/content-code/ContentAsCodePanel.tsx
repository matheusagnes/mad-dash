import { Download, Upload } from 'lucide-react';
import { useRef, useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { useCurrentOrganization } from '@/features/settings/queries';
import { Button } from '@/shared/ui/button';
import { useDownloadContent } from './api';
import { problemOf } from './problem';
import { RepositoryBlock } from './RepositoryBlock';
import { ReviewContent } from './ReviewContent';
import { SpacesBlock } from './SpacesBlock';

/** The content as files: out, in, and in a git repository. For administrators only. */
export function ContentAsCodePanel() {
  const { t } = useTranslation('contentCode');
  const organization = useCurrentOrganization();
  const download = useDownloadContent();
  const picker = useRef<HTMLInputElement>(null);
  const [file, setFile] = useState<File | null>(null);
  const [picked, setPicked] = useState(0);

  return (
    <section className="flex flex-col gap-4">
      <header>
        <h2 className="text-base font-semibold text-foreground">{t('title')}</h2>
        <p className="text-sm text-muted-foreground">{t('subtitle')}</p>
      </header>
      <div className="flex flex-col divide-y divide-border rounded-lg border border-border px-4">
        <Block title={t('exportTitle')} hint={t('exportHint')}>
          <Button
            size="sm"
            variant="outline"
            className="self-start"
            disabled={download.isPending}
            onClick={() => download.mutate(organization.data?.slug ?? 'content')}
          >
            <Download aria-hidden className="h-4 w-4" />
            {t('download')}
          </Button>
          {download.isError && (
            <p role="alert" className="text-sm text-destructive">
              {problemOf(download.error, t)}
            </p>
          )}
        </Block>
        <Block title={t('importTitle')} hint={t('importHint')}>
          <input
            ref={picker}
            type="file"
            accept=".zip,application/zip"
            className="sr-only"
            tabIndex={-1}
            aria-label={t('pick')}
            onChange={(event) => {
              const chosen = event.target.files?.[0];
              event.target.value = ''; // the same name again is another file
              if (chosen === undefined) return;
              setFile(chosen);
              setPicked((n) => n + 1);
            }}
          />
          <div className="flex flex-wrap items-center gap-3 text-sm">
            <Button size="sm" variant="outline" onClick={() => picker.current?.click()}>
              <Upload aria-hidden className="h-4 w-4" />
              {t('pick')}
            </Button>
            {file !== null && <span className="min-w-0 break-all">{file.name}</span>}
          </div>
          {file !== null && (
            <ReviewContent key={picked} origin={file} onDone={() => setFile(null)} />
          )}
        </Block>
        <Block title={t('spaces.title')} hint={t('spaces.hint')}>
          <SpacesBlock />
        </Block>
        <Block title={t('repositoryTitle')} hint={t('repositoryHint')}>
          <RepositoryBlock />
        </Block>
        <Block title={t('cliTitle')} hint={t('cliHint')}>
          <pre className="overflow-x-auto rounded-md bg-muted p-3 text-xs" tabIndex={0}>
            {
              'mad-dash login\nmad-dash export content\nmad-dash plan content\nmad-dash import content'
            }
          </pre>
        </Block>
      </div>
    </section>
  );
}

function Block({ title, hint, children }: { title: string; hint: string; children: ReactNode }) {
  return (
    <div className="flex flex-col gap-3 py-5">
      <div>
        <h3 className="text-sm font-medium text-foreground">{title}</h3>
        <p className="text-xs text-muted-foreground">{hint}</p>
      </div>
      {children}
    </div>
  );
}
