import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { cn } from '@/lib/cn';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/shared/ui/tabs';

/** One task at a time, with query and display values owned by the builder store. */
export function BuilderInspector({
  data,
  visual,
  interactions,
  mobileFirst = false,
}: {
  data: ReactNode;
  visual: ReactNode;
  interactions: ReactNode;
  mobileFirst?: boolean;
}) {
  const { t } = useTranslation('builder');
  return (
    <aside
      aria-label={t('inspector.label')}
      className={cn(
        'min-h-0 min-w-0 border-t border-border lg:overflow-y-auto lg:border-l lg:border-t-0',
        mobileFirst && 'order-first lg:order-last',
      )}
    >
      <h2 className="sr-only">{t('inspector.label')}</h2>
      <Tabs defaultValue="data" className="flex min-h-0 flex-col gap-3 p-3">
        <TabsList aria-label={t('inspector.label')} className="grid w-full grid-cols-3">
          <TabsTrigger value="data">{t('inspector.data')}</TabsTrigger>
          <TabsTrigger value="visual">{t('inspector.visual')}</TabsTrigger>
          <TabsTrigger value="interactions">{t('inspector.interactions')}</TabsTrigger>
        </TabsList>
        <TabsContent value="data" className="mt-0 flex flex-col gap-4 data-[state=inactive]:hidden">
          {data}
        </TabsContent>
        <TabsContent value="visual" className="mt-0 data-[state=inactive]:hidden">
          {visual}
        </TabsContent>
        <TabsContent
          value="interactions"
          className="mt-0 flex flex-col gap-4 data-[state=inactive]:hidden"
        >
          {interactions}
        </TabsContent>
      </Tabs>
    </aside>
  );
}
