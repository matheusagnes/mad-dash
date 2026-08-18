/** Client-side file download helpers (XLSX export, dashboard JSON, etc.). */

export function downloadBlob(blob: Blob, filename: string): void {
  const url = URL.createObjectURL(blob);
  const anchor = document.createElement('a');
  anchor.href = url;
  anchor.download = filename;
  document.body.appendChild(anchor);
  anchor.click();
  anchor.remove();
  // Delay revocation so the click has time to start the download.
  setTimeout(() => URL.revokeObjectURL(url), 1_000);
}

export function downloadBytes(bytes: Uint8Array, filename: string, mimeType: string): void {
  downloadBlob(new Blob([bytes as BlobPart], { type: mimeType }), filename);
}

export function downloadText(text: string, filename: string, mimeType = 'text/plain'): void {
  downloadBlob(new Blob([text], { type: `${mimeType};charset=utf-8` }), filename);
}

export function downloadJson(value: unknown, filename: string): void {
  downloadText(JSON.stringify(value, null, 2), filename, 'application/json');
}
