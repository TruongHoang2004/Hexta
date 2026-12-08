/** The PUT to storage failed; status 0 means the request did not reach it. */
export class StorageUploadError extends Error {
  constructor(public readonly status: number) {
    super(`storage upload failed (${status})`);
    this.name = "StorageUploadError";
  }
}

// Headers the browser owns; setting them is refused or wrong.
const browserHeaders = new Set(["content-length", "host", "connection"]);

/**
 * PUTs the file to the presigned URL with exactly the given headers, reporting progress (0..1).
 * Uses XMLHttpRequest for upload progress; it never sends the API credentials to storage.
 */
export function putToStorage(
  url: string,
  headers: Record<string, string>,
  file: File,
  onProgress: (fraction: number) => void,
  signal: AbortSignal,
): Promise<void> {
  return new Promise((resolve, reject) => {
    if (signal.aborted) {
      reject(new DOMException("Aborted", "AbortError"));
      return;
    }
    const xhr = new XMLHttpRequest();
    const abort = () => xhr.abort();
    xhr.open("PUT", url);
    for (const [name, value] of Object.entries(headers)) {
      if (!browserHeaders.has(name.toLowerCase())) xhr.setRequestHeader(name, value);
    }
    xhr.upload.onprogress = (event) => {
      if (event.lengthComputable && event.total > 0) onProgress(event.loaded / event.total);
    };
    xhr.onload = () => {
      signal.removeEventListener("abort", abort);
      if (xhr.status >= 200 && xhr.status < 300) resolve();
      else reject(new StorageUploadError(xhr.status));
    };
    xhr.onerror = () => {
      signal.removeEventListener("abort", abort);
      reject(new StorageUploadError(0));
    };
    xhr.onabort = () => {
      signal.removeEventListener("abort", abort);
      reject(new DOMException("Aborted", "AbortError"));
    };
    signal.addEventListener("abort", abort, { once: true });
    xhr.send(file);
  });
}
