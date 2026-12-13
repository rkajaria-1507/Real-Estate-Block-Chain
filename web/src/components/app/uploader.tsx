'use client';

import { FileUp, RotateCcw, X } from 'lucide-react';
import { useRouter } from 'next/navigation';
import { useRef, useState } from 'react';
import { Button } from '@/components/ui/button';
import { cn } from '@/components/ui/cn';
import { formatBytes } from '@/lib/format/text';
import { truncateMiddle } from '@/lib/format/hash';
import { preflight, uploadFile, UploadAbortedError, type UploadProgress } from '@/lib/upload/chunker';

type Row = {
  key: string;
  file: File;
  state: 'queued' | 'working' | 'done' | 'failed' | 'cancelled';
  progress?: UploadProgress;
  message?: string;
  sha256?: string;
  controller?: AbortController;
};

/**
 * Chunked uploads with per-file progress, retry and cancel. Each completed
 * upload is handed to onUploaded (which attaches it to a submission or a
 * sourced document on the server).
 */
export function Uploader({
  onUploaded,
  label = 'Add files',
  multiple = true,
}: {
  onUploaded: (uploadId: string, file: File) => Promise<{ ok: boolean; message?: string }>;
  label?: string;
  multiple?: boolean;
}) {
  const [rows, setRows] = useState<Row[]>([]);
  const [dragging, setDragging] = useState(false);
  const input = useRef<HTMLInputElement>(null);
  const router = useRouter();

  const patch = (key: string, p: Partial<Row>) =>
    setRows((rs) => rs.map((r) => (r.key === key ? { ...r, ...p } : r)));

  async function run(row: Row) {
    const controller = new AbortController();
    patch(row.key, { state: 'working', controller, message: undefined });
    try {
      const done = await uploadFile(row.file, {
        signal: controller.signal,
        onProgress: (progress) => patch(row.key, { progress }),
      });
      const attached = await onUploaded(done.id, row.file);
      if (!attached.ok) {
        patch(row.key, {
          state: 'failed',
          message: attached.message ?? 'Uploaded, but could not be attached.',
        });
        return;
      }
      patch(row.key, { state: 'done', sha256: done.sha256 });
      router.refresh();
    } catch (e) {
      if (e instanceof UploadAbortedError) patch(row.key, { state: 'cancelled', message: 'Cancelled.' });
      else patch(row.key, { state: 'failed', message: e instanceof Error ? e.message : 'Upload failed.' });
    }
  }

  function add(files: FileList | File[]) {
    const list = Array.from(files).slice(0, multiple ? 20 : 1);
    const fresh: Row[] = list.map((file) => {
      const problem = preflight(file);
      return {
        key: `${file.name}-${file.size}-${crypto.randomUUID()}`,
        file,
        state: problem ? 'failed' : 'queued',
        message: problem ?? undefined,
      };
    });
    setRows((rs) => [...rs, ...fresh]);
    // One file at a time keeps each part request small and ordered.
    void (async () => {
      for (const r of fresh) if (r.state === 'queued') await run(r);
    })();
  }

  return (
    <div className="space-y-4">
      <div
        onDragOver={(e) => {
          e.preventDefault();
          setDragging(true);
        }}
        onDragLeave={() => setDragging(false)}
        onDrop={(e) => {
          e.preventDefault();
          setDragging(false);
          add(e.dataTransfer.files);
        }}
        className={cn(
          'flex flex-col items-center gap-3 rounded-lg border-2 border-dashed px-6 py-8 text-center transition-colors duration-150',
          dragging ? 'border-brand bg-brand-tint' : 'border-rule-strong bg-card',
        )}
      >
        <FileUp size={24} aria-hidden className="text-ink-muted" />
        <p className="text-ink-muted text-sm">Drop PDF, JPEG, PNG or TIFF files here, up to 25 MB each.</p>
        <input
          ref={input}
          type="file"
          multiple={multiple}
          accept=".pdf,.jpg,.jpeg,.png,.tif,.tiff,application/pdf,image/jpeg,image/png,image/tiff"
          className="sr-only"
          aria-label={label}
          onChange={(e) => {
            if (e.target.files) add(e.target.files);
            e.target.value = '';
          }}
        />
        <Button variant="secondary" onClick={() => input.current?.click()}>
          {label}
        </Button>
      </div>
      {rows.length ? (
        <ul
          aria-label="Files being uploaded"
          className="divide-rule border-rule bg-card divide-y rounded-lg border"
        >
          {rows.map((r) => {
            const pct = r.progress
              ? Math.round((r.progress.sentBytes / Math.max(r.progress.totalBytes, 1)) * 100)
              : 0;
            const phase =
              r.state === 'working'
                ? r.progress?.phase === 'hashing'
                  ? 'Fingerprinting…'
                  : r.progress?.phase === 'finishing'
                    ? 'Checking and encrypting…'
                    : `Sending ${pct}%`
                : r.state === 'done'
                  ? 'Uploaded'
                  : r.state === 'queued'
                    ? 'Waiting'
                    : (r.message ?? '');
            return (
              <li key={r.key} className="space-y-2 px-4 py-3">
                <div className="flex items-center justify-between gap-3">
                  <div className="min-w-0">
                    <p className="truncate text-sm font-medium">{r.file.name}</p>
                    <p className="text-ink-muted text-[0.75rem]">
                      {formatBytes(r.file.size)}
                      {r.sha256 ? (
                        <span className="ml-2 font-mono">sha256 {truncateMiddle(r.sha256, 8, 6)}</span>
                      ) : null}
                    </p>
                  </div>
                  <div className="flex shrink-0 items-center gap-2">
                    <span
                      aria-live="polite"
                      className={cn(
                        'text-[0.8125rem]',
                        r.state === 'failed'
                          ? 'text-danger'
                          : r.state === 'done'
                            ? 'text-success'
                            : 'text-ink-muted',
                      )}
                    >
                      {phase}
                    </span>
                    {r.state === 'working' ? (
                      <Button
                        variant="ghost"
                        size="sm"
                        onClick={() => r.controller?.abort()}
                        aria-label={`Cancel ${r.file.name}`}
                      >
                        <X size={14} aria-hidden />
                      </Button>
                    ) : null}
                    {(r.state === 'failed' || r.state === 'cancelled') && !preflight(r.file) ? (
                      <Button
                        variant="ghost"
                        size="sm"
                        onClick={() => void run(r)}
                        aria-label={`Retry ${r.file.name}`}
                      >
                        <RotateCcw size={14} aria-hidden />
                      </Button>
                    ) : null}
                  </div>
                </div>
                {r.state === 'working' ? (
                  <div
                    role="progressbar"
                    aria-label={`Uploading ${r.file.name}`}
                    aria-valuemin={0}
                    aria-valuemax={100}
                    aria-valuenow={pct}
                    className="bg-rule h-1 overflow-hidden rounded-full"
                  >
                    <div
                      className="bg-brand h-full transition-[width] duration-200"
                      style={{ width: `${pct}%` }}
                    />
                  </div>
                ) : null}
              </li>
            );
          })}
        </ul>
      ) : null}
    </div>
  );
}
