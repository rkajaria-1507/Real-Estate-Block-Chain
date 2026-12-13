'use client';

import { FileUp, ShieldCheck } from 'lucide-react';
import { useId, useRef, useState, useTransition } from 'react';
import { Button } from '@/components/ui/button';
import { inputClass } from '@/components/ui/field';
import { cn } from '@/components/ui/cn';
import { formatBytes } from '@/lib/format/text';
import { sha256Hex } from '@/lib/upload/chunker';
import { CheckResult } from './result';
import { checkFingerprint, type CheckOutcome } from './actions';

export function Checker() {
  const [outcome, setOutcome] = useState<CheckOutcome | null>(null);
  const [fileInfo, setFileInfo] = useState<{ name: string; size: number } | null>(null);
  const [hashing, setHashing] = useState(false);
  const [dragging, setDragging] = useState(false);
  const [pasted, setPasted] = useState('');
  const [pending, start] = useTransition();
  const inputRef = useRef<HTMLInputElement>(null);
  const pasteId = useId();
  const busy = hashing || pending;

  async function handleFile(file: File) {
    setOutcome(null);
    setFileInfo({ name: file.name, size: file.size });
    setHashing(true);
    try {
      const hex = await sha256Hex(file);
      setPasted(hex);
      start(async () => setOutcome(await checkFingerprint(hex)));
    } catch {
      setOutcome({
        ok: false,
        message: 'Your browser could not read that file. Try another browser or paste the fingerprint.',
      });
    } finally {
      setHashing(false);
    }
  }

  return (
    <div className="space-y-6">
      <div
        onDragOver={(e) => {
          e.preventDefault();
          setDragging(true);
        }}
        onDragLeave={() => setDragging(false)}
        onDrop={(e) => {
          e.preventDefault();
          setDragging(false);
          const f = e.dataTransfer.files[0];
          if (f) void handleFile(f);
        }}
        className={cn(
          'flex flex-col items-center gap-4 rounded-lg border-2 border-dashed px-6 py-12 text-center transition-colors duration-150',
          dragging ? 'border-brand bg-brand-tint' : 'border-rule-strong bg-card',
        )}
      >
        <FileUp size={28} className="text-ink-muted" aria-hidden />
        <div className="space-y-1">
          <p className="font-display text-xl">Drop a file here</p>
          <p className="text-ink-muted text-sm">
            It is fingerprinted in this browser.{' '}
            <strong className="text-ink font-medium">The file never leaves your device.</strong>
          </p>
        </div>
        <input
          ref={inputRef}
          type="file"
          className="sr-only"
          id="check-file"
          aria-label="Choose a file to fingerprint"
          onChange={(e) => {
            const f = e.target.files?.[0];
            if (f) void handleFile(f);
            e.target.value = '';
          }}
        />
        <Button variant="secondary" onClick={() => inputRef.current?.click()} disabled={busy}>
          Choose a file
        </Button>
        {fileInfo ? (
          <p className="text-ink-muted font-mono text-xs">
            {fileInfo.name} · {formatBytes(fileInfo.size)}
          </p>
        ) : null}
      </div>

      <form
        className="space-y-2"
        onSubmit={(e) => {
          e.preventDefault();
          setFileInfo(null);
          start(async () => setOutcome(await checkFingerprint(pasted)));
        }}
      >
        <label htmlFor={pasteId} className="block text-sm font-medium">
          Or paste a SHA-256 fingerprint
        </label>
        <div className="flex flex-col gap-2 sm:flex-row">
          <input
            id={pasteId}
            name="sha256"
            value={pasted}
            onChange={(e) => setPasted(e.target.value)}
            spellCheck={false}
            autoComplete="off"
            placeholder="64 characters, 0–9 and a–f"
            className={cn(inputClass, 'h-10 font-mono text-[0.8125rem]')}
          />
          <Button type="submit" disabled={busy || !pasted.trim()}>
            <ShieldCheck size={16} aria-hidden /> Check
          </Button>
        </div>
      </form>

      <div aria-live="polite" role="status">
        {hashing ? <p className="text-ink-muted text-sm">Computing the fingerprint…</p> : null}
        {pending ? <p className="text-ink-muted text-sm">Looking it up in the ledger…</p> : null}
        {!busy && outcome ? (
          outcome.ok ? (
            <CheckResult result={outcome.result} />
          ) : (
            <p className="border-danger/30 bg-danger-tint rounded-md border px-4 py-3 text-sm">
              {outcome.message}
            </p>
          )
        ) : null}
      </div>
    </div>
  );
}
