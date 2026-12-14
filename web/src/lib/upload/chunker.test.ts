import { describe, expect, it, vi } from 'vitest';
import { planParts, preflight, uploadFile, UploadAbortedError, withRetry } from './chunker';

const MiB = 1024 * 1024;

describe('planParts', () => {
  it('splits into 4 MiB parts with a remainder', () => {
    const parts = planParts(9 * MiB + 5, 4 * MiB);
    expect(parts).toEqual([
      { partNumber: 1, start: 0, end: 4 * MiB },
      { partNumber: 2, start: 4 * MiB, end: 8 * MiB },
      { partNumber: 3, start: 8 * MiB, end: 9 * MiB + 5 },
    ]);
  });
  it('handles an exact multiple and a tiny file', () => {
    expect(planParts(8 * MiB, 4 * MiB)).toHaveLength(2);
    expect(planParts(1, 4 * MiB)).toEqual([{ partNumber: 1, start: 0, end: 1 }]);
  });
  it('refuses nonsense', () => {
    expect(() => planParts(0, 10)).toThrow(RangeError);
    expect(() => planParts(10, 0)).toThrow(RangeError);
  });
});

describe('preflight', () => {
  it('accepts allowed types under 25 MB', () => {
    expect(preflight({ name: 'deed.pdf', size: 10, type: 'application/pdf' })).toBeNull();
    expect(preflight({ name: 'scan.TIF', size: 10, type: '' })).toBeNull();
  });
  it('explains what is wrong', () => {
    expect(preflight({ name: 'a.pdf', size: 0, type: 'application/pdf' })).toMatch(/empty/);
    expect(preflight({ name: 'a.pdf', size: 26 * MiB, type: 'application/pdf' })).toMatch(/25 MB/);
    expect(preflight({ name: 'a.docx', size: 10, type: 'application/msword' })).toMatch(/not a PDF/);
  });
});

describe('withRetry', () => {
  it('retries until success', async () => {
    let n = 0;
    const r = await withRetry(
      async () => {
        n++;
        if (n < 3) throw new Error('flaky');
        return 'ok';
      },
      { baseMs: 1 },
    );
    expect(r).toBe('ok');
    expect(n).toBe(3);
  });
  it('does not retry non-retryable errors', async () => {
    const fn = vi.fn(async () => {
      throw new Error('nope');
    });
    await expect(withRetry(fn, { baseMs: 1, retryable: () => false })).rejects.toThrow('nope');
    expect(fn).toHaveBeenCalledTimes(1);
  });
  it('stops when aborted', async () => {
    const c = new AbortController();
    c.abort();
    await expect(withRetry(async () => 1, { signal: c.signal })).rejects.toBeInstanceOf(UploadAbortedError);
  });
});

describe('uploadFile', () => {
  it('creates, sends each part, retries a failed part and completes', async () => {
    const bytes = new Uint8Array(10).map((_, i) => i);
    const file = new File([bytes], 'deed.pdf', { type: 'application/pdf' });
    const calls: string[] = [];
    let part2Failures = 1;
    const fetchImpl = vi.fn(async (url: RequestInfo | URL, init?: RequestInit) => {
      const u = String(url);
      calls.push(`${init?.method} ${u}`);
      if (u === '/api/uploads') {
        const body = JSON.parse(String(init?.body)) as { sha256: string; size: number };
        expect(body.size).toBe(10);
        expect(body.sha256).toMatch(/^[0-9a-f]{64}$/);
        return Response.json({ id: 'u1', partSize: 4 }, { status: 201 });
      }
      if (u === '/api/uploads/u1/parts/2' && part2Failures-- > 0)
        return Response.json({ message: 'boom' }, { status: 502 });
      if (u.startsWith('/api/uploads/u1/parts/')) return Response.json({});
      if (u === '/api/uploads/u1/complete') {
        return Response.json({
          id: 'u1',
          result: { sha256: 'f'.repeat(64), sizeBytes: 10, mediaType: 'application/pdf' },
        });
      }
      throw new Error(`unexpected ${u}`);
    });
    const progress: number[] = [];
    const done = await uploadFile(file, {
      fetchImpl: fetchImpl as unknown as typeof fetch,
      onProgress: (p) => progress.push(p.sentBytes),
    });
    expect(done).toEqual({ id: 'u1', sha256: 'f'.repeat(64), sizeBytes: 10, mediaType: 'application/pdf' });
    expect(calls.filter((c) => c.startsWith('PUT'))).toEqual([
      'PUT /api/uploads/u1/parts/1',
      'PUT /api/uploads/u1/parts/2',
      'PUT /api/uploads/u1/parts/2',
      'PUT /api/uploads/u1/parts/3',
    ]);
    expect(progress).toContain(10);
  });

  it('does not retry a 4xx and surfaces the message', async () => {
    const file = new File([new Uint8Array(3)], 'x.pdf', { type: 'application/pdf' });
    const fetchImpl = vi.fn(async (url: RequestInfo | URL) => {
      const u = String(url);
      if (u === '/api/uploads') return Response.json({ id: 'u2', partSize: 4 }, { status: 201 });
      if (u.includes('/parts/'))
        return Response.json(
          { message: 'Only PDF, JPEG, PNG or TIFF files can be uploaded.' },
          { status: 422 },
        );
      return Response.json({});
    });
    await expect(uploadFile(file, { fetchImpl: fetchImpl as unknown as typeof fetch })).rejects.toThrow(
      /Only PDF/,
    );
    expect(fetchImpl.mock.calls.filter((c) => String(c[0]).includes('/parts/'))).toHaveLength(1);
  });
});
