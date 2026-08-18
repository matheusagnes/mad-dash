/**
 * The one line every delete confirmation in the studio now carries: deleting
 * is reversible, and here is where the object goes.
 *
 * It sits NEXT TO the dialog's description rather than inside it, because
 * `AlertDialogDescription` renders a `<p>` and this line carries a link — and
 * because each domain keeps owning its own wording about what deleting means
 * ("the dashboard's published versions stay", "items are uncollected"), while
 * this sentence is identical everywhere.
 *
 * No day count: retention is a server setting, and a number hardcoded into a
 * dialog would start lying the moment an operator changes
 * `MD_TRASH_RETENTION_DAYS`. The trash screen reads the real value from the
 * API and shows it there.
 */
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';

export function TrashNotice() {
  const { t } = useTranslation('trash');

  return (
    <p className="text-sm text-muted-foreground">
      {t('notice.text')}{' '}
      <Link to="/lixeira" className="underline">
        {t('notice.link')}
      </Link>
    </p>
  );
}
