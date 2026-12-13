import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';
import { Hash } from './hash';

const H = '6aaaf58e1c653c0714ea3defff28e957321320e6e9f1f312a0c0a135177e888b';

describe('Hash', () => {
  it('shows a truncated hash but exposes the full value to assistive tech', () => {
    render(<Hash value={H} label="content hash" head={8} tail={6} />);
    expect(screen.getByText('6aaaf58e…7e888b')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: new RegExp(H) })).toBeInTheDocument();
  });

  it('copies the full value', async () => {
    const user = userEvent.setup();
    const writeText = vi.fn(async () => undefined);
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true });
    render(<Hash value={H} label="content hash" />);
    await user.click(screen.getByRole('button'));
    expect(writeText).toHaveBeenCalledWith(H);
    expect(await screen.findByText('Copied')).toBeInTheDocument();
  });
});
