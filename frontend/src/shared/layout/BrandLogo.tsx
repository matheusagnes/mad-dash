/** The logo of the organization, with the one for dark pages when it has one. */
import { type Brand, type BrandImage, brandFile } from '../look';

const MOST = { width: 200, height: 40 };

/** A picture in SVG often has no size of its own, and would take no room beside other things. */
function sizeOf({ width, height }: BrandImage) {
  if (!(width > 0 && height > 0)) return undefined;
  const scale = Math.min(MOST.width / width, MOST.height / height);
  return { width: Math.round(width * scale), aspectRatio: `${width} / ${height}` };
}

export function BrandLogo({ brand, base, name }: { brand: Brand; base: string; name: string }) {
  const shown = [brand.logo, brand.logoDark].map((image) => {
    const src = brandFile(image, base);
    return image && src && { src, style: sizeOf(image) };
  });
  const [light, dark] = shown;
  if (!light || !dark) {
    const only = light || dark;
    return only ? <img className="blogo" {...only} alt={name} /> : null;
  }
  return (
    <>
      <img className="blogo blogo-light" {...light} alt={name} />
      <img className="blogo blogo-dark" {...dark} alt={name} />
    </>
  );
}
