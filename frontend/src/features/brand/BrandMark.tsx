import { BarChart3 } from 'lucide-react';
import { apiUrl } from '@/lib/http';
import { type Brand, brandFile } from '@/shared/look';
import { BrandLogo } from '@/shared/layout/BrandLogo';
import { APP_NAME } from './studio-look';

/** The logo, or the icon beside the name. Short is for where only a small square fits. */
export function BrandMark({ brand, isShort = false }: { brand?: Brand; isShort?: boolean }) {
  const name = brand?.name ?? APP_NAME;
  if (brand && !isShort && (brand.logo || brand.logoDark)) {
    return <BrandLogo brand={brand} base={apiUrl('')} name={name} />;
  }
  const icon = brandFile(brand?.icon, apiUrl(''));
  return (
    <>
      {icon === undefined ? (
        <span className="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg bg-primary text-primary-foreground">
          <BarChart3 className="h-[18px] w-[18px]" />
        </span>
      ) : (
        <img
          src={icon}
          alt={isShort ? name : ''}
          className="h-8 w-8 shrink-0 rounded-lg object-contain"
        />
      )}
      {!isShort && (
        <span className="truncate text-base font-bold tracking-tight text-foreground">{name}</span>
      )}
    </>
  );
}
