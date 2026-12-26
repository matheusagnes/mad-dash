// Attachment formats for a scheduled digest.
//
// Two checkboxes rather than a single "attach files" switch, because the two
// formats answer different needs: a CSV per widget is what gets dropped into
// another tool, an XLSX workbook is what a person opens. The labels say which
// is which — "um arquivo por widget" vs "uma aba por widget" — since that is
// the only difference a user cannot guess.
//
// The copy also states the two limits the server enforces, because both are
// invisible until they bite: files ride along with the EMAIL deliveries only
// (Slack and webhooks get the numbers inline), and a file over the configured
// size cap is dropped in favour of a link, with the email saying so.
import { useTranslation } from 'react-i18next';
import { useMayDownload } from '@/features/downloads/api';
import { Checkbox } from '@/shared/ui/checkbox';
import { ATTACHMENT_FORMATS, type AttachmentFormat } from '../types';

interface Props {
  value: AttachmentFormat[];
  onChange: (formats: AttachmentFormat[]) => void;
  idPrefix: string;
}

export function AttachmentPicker({ value, onChange, idPrefix }: Props) {
  const { t } = useTranslation('channels');
  const mayDownload = useMayDownload();

  const toggle = (format: AttachmentFormat, checked: boolean) => {
    // Kept in the canonical order so the payload does not depend on click order.
    onChange(
      checked
        ? ATTACHMENT_FORMATS.filter((one) => one === format || value.includes(one))
        : value.filter((one) => one !== format),
    );
  };

  return (
    <div className="space-y-1.5">
      <p className="text-xs font-medium">{t('attachments.label')}</p>

      <ul className="space-y-1">
        {ATTACHMENT_FORMATS.map((format) => {
          const id = `${idPrefix}-attachment-${format}`;

          return (
            <li key={format} className="flex items-center gap-2">
              <Checkbox
                id={id}
                checked={value.includes(format)}
                // One chosen before can still be taken out.
                disabled={!mayDownload && !value.includes(format)}
                onCheckedChange={(checked) => toggle(format, checked === true)}
              />
              <label htmlFor={id} className="text-xs">
                {t(`attachments.${format}`)}
              </label>
            </li>
          );
        })}
      </ul>

      <p className="text-[10px] text-muted-foreground">
        {t(mayDownload ? 'attachments.hint' : 'attachments.denied')}
      </p>
    </div>
  );
}
