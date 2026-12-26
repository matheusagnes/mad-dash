import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Input } from '@/shared/ui/input';
import type { Service } from './api';

/** Above this many, a list is searched and not only read. */
const MANY = 12;

export function ServicePicker({
  services,
  onPick,
}: {
  services: Service[];
  onPick: (service: Service) => void;
}) {
  const { t } = useTranslation('connectors');
  const [search, setSearch] = useState('');
  const wanted = search.trim().toLowerCase();
  const found = services.filter((service) =>
    `${service.title} ${t(`services.${service.name}`, { defaultValue: '' })}`
      .toLowerCase()
      .includes(wanted),
  );
  const categories = [...new Set(found.map((service) => service.category))];

  return (
    <div className="flex flex-col gap-6">
      {services.length > MANY && (
        <Input
          type="search"
          className="max-w-sm"
          aria-label={t('searchService')}
          placeholder={t('searchService')}
          value={search}
          onChange={(event) => setSearch(event.target.value)}
        />
      )}
      {found.length === 0 && <p className="text-sm text-muted-foreground">{t('noService')}</p>}
      {categories.map((category) => (
        <section key={category} aria-labelledby={`category-${category}`}>
          <h2 id={`category-${category}`} className="mb-3 text-sm font-semibold">
            {t(`categories.${category}`)}
          </h2>
          <ul className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
            {found
              .filter((service) => service.category === category)
              .map((service) => (
                <li key={service.name}>
                  <button
                    type="button"
                    className="flex h-full min-h-11 w-full flex-col gap-1 rounded-lg border bg-card p-4 text-left transition-colors hover:border-primary/40 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
                    onClick={() => onPick(service)}
                  >
                    <span className="text-sm font-medium">{service.title}</span>
                    <span className="text-xs text-muted-foreground">
                      {t(`services.${service.name}`, { defaultValue: '' })}
                    </span>
                  </button>
                </li>
              ))}
          </ul>
        </section>
      ))}
    </div>
  );
}
