import { Hash } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Button } from '@/shared/ui/button';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuTrigger,
} from '@/shared/ui/dropdown-menu';
import { SNIPPET_KINDS, type Snippet } from './api';
import { usable } from './text';

/** Puts in the text what repeats. A variable goes with its name, and becomes its value later. */
export function SnippetMenu({
  snippets,
  customer,
  onChoose,
}: {
  snippets: Snippet[];
  customer: string;
  onChoose: (words: string) => void;
}) {
  const { t } = useTranslation('posts');
  const own = usable(snippets, customer);
  if (own.length === 0) return null;
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button type="button" size="sm" variant="ghost">
          <Hash aria-hidden className="h-4 w-4" />
          {t('snippets.insert')}
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="max-h-80 max-w-72 overflow-y-auto">
        {SNIPPET_KINDS.map((kind) => {
          const some = own.filter((one) => one.kind === kind);
          return (
            some.length > 0 && (
              <div key={kind} role="group" aria-label={t(`snippets.kinds.${kind}`)}>
                <DropdownMenuLabel>{t(`snippets.kinds.${kind}`)}</DropdownMenuLabel>
                {some.map((one) => (
                  <DropdownMenuItem
                    key={one.ulid}
                    onSelect={() => onChoose(kind === 'variable' ? `{{${one.name}}}` : one.text)}
                  >
                    <span className="min-w-0">
                      <span className="block break-words">{one.name}</span>
                      <span className="block truncate text-xs text-muted-foreground">
                        {one.text}
                      </span>
                    </span>
                  </DropdownMenuItem>
                ))}
              </div>
            )
          );
        })}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
