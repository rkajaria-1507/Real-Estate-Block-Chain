import { render, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { CheckResult } from './result';

const sha = 'a'.repeat(64);

describe('CheckResult', () => {
  it('explains a miss without calling the document false', () => {
    render(<CheckResult result={{ sha256: sha, found: false }} />);
    expect(screen.getByTestId('check-not-found')).toHaveTextContent('does not mean the document is false');
  });

  it('shows the seal, checkpoint and a Basescan link when anchored', () => {
    const tx = `0x${'12'.repeat(32)}`;
    render(
      <CheckResult
        result={{
          sha256: sha,
          found: true,
          firstRecordedAt: '2026-12-13T06:30:00Z',
          entrySeq: 42,
          anchoring: {
            status: 'anchored',
            checkpoint: {
              checkpointHash: 'b'.repeat(64),
              keyId: 'ck-2026-12',
              issuedAt: '2026-12-13T06:40:00Z',
              witnesses: [
                {
                  method: 'evm',
                  status: 'confirmed',
                  simulated: false,
                  details: { chain_id: 84532, tx_hash: tx },
                },
              ],
            },
          },
        }}
      />,
    );
    expect(screen.getByRole('img', { name: 'Anchored' })).toBeInTheDocument();
    expect(screen.getByText(/recorded on 13 Dec 2026, 12:00 IST/)).toBeInTheDocument();
    expect(screen.getByRole('link', { name: /View on explorer/ })).toHaveAttribute(
      'href',
      `https://sepolia.basescan.org/tx/${tx}`,
    );
  });
});
