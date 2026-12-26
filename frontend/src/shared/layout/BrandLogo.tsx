/** The logo of the organization, with the one for dark pages when it has one. */
import { type Brand, brandFile } from '../look';

export function BrandLogo({ brand, base, name }: { brand: Brand; base: string; name: string }) {
  const light = brandFile(brand.logo, base);
  const dark = brandFile(brand.logoDark, base);
  if (light === undefined && dark === undefined) return null;
  if (light === undefined || dark === undefined) {
    return <img className="blogo" src={light ?? dark} alt={name} />;
  }
  return (
    <>
      <img className="blogo blogo-light" src={light} alt={name} />
      <img className="blogo blogo-dark" src={dark} alt={name} />
    </>
  );
}
