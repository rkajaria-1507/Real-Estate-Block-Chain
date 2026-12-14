import { toHex } from '@/lib/format/hash';

export const MAX_UPLOAD_BYTES = 25 * 1024 * 1024;
export const ALLOWED_TYPES = ['application/pdf', 'image/jpeg', 'image/png', 'image/tiff'] as const;

export type PartPlan = { partNumber: number; start: number; end: number };

/** Splits size bytes into parts of partSize (the last one carries the remainder). Part numbers start at 1. */
export function planParts(size: number, partSize: number): PartPlan[] {
  if (!Number.isInteger(size) || size < 1) throw new RangeError('size must be a positive integer');
  if (!Number.isInteger(partSize) || partSize < 1)
    throw new RangeError('partSize must be a positive integer');
  const parts: PartPlan[] = [];
  for (let start = 0, n = 1; start < size; start += partSize, n++) {
    parts.push({ partNumber: n, start, end: Math.min(start + partSize, size) });
  }
  return parts;
}

/** Why a file cannot be uploaded, or null. Checked again by the server from the bytes. */
export function preflight(file: { size: number; type: string; name: string }): string | null {
  if (file.size === 0) return `${file.name} is empty.`;
  if (file.size > MAX_UPLOAD_BYTES) return `${file.name} is larger than 25 MB.`;
  const ok =
    (ALLOWED_TYPES as readonly string[]).includes(file.type) || /\.(pdf|jpe?g|png|tiff?)$/i.test(file.name);
  if (!ok) return `${file.name} is not a PDF, JPEG, PNG or TIFF.`;
  return null;
}

export async function sha256Hex(data: Blob | ArrayBuffer): Promise<string> {
  const buf = data instanceof Blob ? await data.arrayBuffer() : data;
  return toHex(await crypto.subtle.digest('SHA-256', buf));
}

export class UploadAbortedError extends Error {
  constructor() {
    super('Upload cancelled');
    this.name = 'UploadAbortedError';
  }
}

export class UploadFailedError extends Error {
  constructor(message: string) {
    super(message);
    this.name = 'UploadFailedError';
  }
}

/** Retries fn with exponential backoff (300 ms, 900 ms, 2.7 s) unless aborted or told not to. */
export async function withRetry<T>(
  fn: (attempt: number) => Promise<T>,
  opts: {
    attempts?: number;
    baseMs?: number;
    signal?: AbortSignal;
    retryable?: (e: unknown) => boolean;
  } = {},
): Promise<T> {
  const attempts = opts.attempts ?? 3;
  const base = opts.baseMs ?? 300;
  let last: unknown;
  for (let i = 0; i < attempts; i++) {
    if (opts.signal?.aborted) throw new UploadAbortedError();
    try {
      return await fn(i);
    } catch (e) {
      last = e;
      if (e instanceof UploadAbortedError || (opts.retryable && !opts.retryable(e))) throw e;
      if (i < attempts - 1) {
        await new Promise<void>((resolve, reject) => {
          const t = setTimeout(resolve, base * 3 ** i);
          opts.signal?.addEventListener(
            'abort',
            () => {
              clearTimeout(t);
              reject(new UploadAbortedError());
            },
            { once: true },
          );
        });
      }
    }
  }
  throw last;
}

export type UploadProgress = {
  phase: 'hashing' | 'sending' | 'finishing';
  sentBytes: number;
  totalBytes: number;
};

export type CompletedUpload = { id: string; sha256: string; sizeBytes: number; mediaType: string };

type Json = Record<string, unknown>;

class HttpError extends Error {
  constructor(
    readonly status: number,
    message: string,
  ) {
    super(message);
  }
}

async function readError(res: Response): Promise<HttpError> {
  let message = `Upload failed (${res.status}).`;
  try {
    const body = (await res.json()) as Json;
    if (typeof body.message === 'string') message = body.message;
  } catch {
    // keep the generic message
  }
  return new HttpError(res.status, message);
}

const retryable = (e: unknown) => !(e instanceof HttpError) || e.status >= 500 || e.status === 429;

/**
 * Uploads one file through the web app's own route handlers (never straight to
 * the API): create, parts of at most partSize, complete. The browser's SHA-256
 * is a hint; the server recomputes it and refuses a mismatch.
 */
export async function uploadFile(
  file: File,
  opts: { onProgress?: (p: UploadProgress) => void; signal?: AbortSignal; fetchImpl?: typeof fetch } = {},
): Promise<CompletedUpload> {
  const f = opts.fetchImpl ?? fetch;
  const report = (p: UploadProgress) => opts.onProgress?.(p);
  report({ phase: 'hashing', sentBytes: 0, totalBytes: file.size });
  const sha256 = await sha256Hex(file);
  if (opts.signal?.aborted) throw new UploadAbortedError();

  const createRes = await f('/api/uploads', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({
      filename: file.name,
      size: file.size,
      sha256,
      contentType: file.type || undefined,
    }),
    signal: opts.signal,
  });
  if (!createRes.ok) throw new UploadFailedError((await readError(createRes)).message);
  const upload = (await createRes.json()) as { id: string; partSize: number };

  const abort = async () => {
    await f(`/api/uploads/${upload.id}`, { method: 'DELETE' }).catch(() => undefined);
  };

  try {
    let sent = 0;
    for (const part of planParts(file.size, upload.partSize)) {
      const blob = file.slice(part.start, part.end);
      await withRetry(
        async () => {
          const res = await f(`/api/uploads/${upload.id}/parts/${part.partNumber}`, {
            method: 'PUT',
            headers: { 'Content-Type': 'application/octet-stream' },
            body: blob,
            signal: opts.signal,
          });
          if (!res.ok) throw await readError(res);
        },
        { signal: opts.signal, retryable },
      );
      sent += part.end - part.start;
      report({ phase: 'sending', sentBytes: sent, totalBytes: file.size });
    }
    report({ phase: 'finishing', sentBytes: file.size, totalBytes: file.size });
    const done = await withRetry(
      async () => {
        const res = await f(`/api/uploads/${upload.id}/complete`, { method: 'POST', signal: opts.signal });
        if (!res.ok) throw await readError(res);
        return (await res.json()) as {
          id: string;
          result: { sha256: string; sizeBytes: number; mediaType: string };
        };
      },
      { signal: opts.signal, retryable },
    );
    return { id: done.id, ...done.result };
  } catch (e) {
    if (opts.signal?.aborted || (e instanceof DOMException && e.name === 'AbortError')) {
      await abort();
      throw new UploadAbortedError();
    }
    if (e instanceof HttpError) throw new UploadFailedError(e.message);
    throw e;
  }
}
