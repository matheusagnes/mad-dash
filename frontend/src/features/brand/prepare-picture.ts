/** The largest side of a photo that a card needs, on a screen with small pixels too. */
const LARGEST = 2000;
/** Below this, the file goes as it is. */
const SMALL = 1_500_000;

/**
 * Makes a photo smaller before it is sent: the ones of a phone are larger than the server takes.
 * Drawing it also turns it the way it was taken.
 */
export async function preparePicture(file: File): Promise<Blob> {
  if (!/^image\/(jpeg|webp|avif|heic|bmp|png)$/.test(file.type)) return file;
  let picture: ImageBitmap;
  try {
    picture = await createImageBitmap(file, { imageOrientation: 'from-image' });
  } catch {
    // The server says what is wrong with it.
    return file;
  }
  const scale = Math.min(1, LARGEST / Math.max(picture.width, picture.height));
  const isTaken = file.type === 'image/png' || file.type === 'image/jpeg';
  // What a camera says about the way up is lost in the server.
  if (scale === 1 && file.size <= SMALL && file.type === 'image/png') {
    picture.close();
    return file;
  }
  const canvas = document.createElement('canvas');
  canvas.width = Math.round(picture.width * scale);
  canvas.height = Math.round(picture.height * scale);
  canvas.getContext('2d')?.drawImage(picture, 0, 0, canvas.width, canvas.height);
  picture.close();
  const type = file.type === 'image/png' || !isTaken ? 'image/png' : 'image/jpeg';
  const drawn = await new Promise<Blob | null>((done) => canvas.toBlob(done, type, 0.88));
  if (!drawn) return file;
  if (type === 'image/png' && drawn.size > SMALL) {
    // A photo with nothing to see through is much smaller as a JPEG.
    const smaller = await new Promise<Blob | null>((done) =>
      canvas.toBlob(done, 'image/jpeg', 0.88),
    );
    return smaller ?? drawn;
  }
  return drawn;
}
