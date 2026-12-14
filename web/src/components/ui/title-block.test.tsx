import { render, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { titleParts } from '@/lib/format/property';
import { TitleBlock } from './title-block';

describe('TitleBlock', () => {
  it('renders a plot the way the registers write it, old dag marked', () => {
    const parts = titleParts({
      kind: 'plot',
      locality: 'Kalpanagar (fictional)',
      identifiers: [
        { scheme: 'wb_rs_dag', schemeLabel: 'RS dag (plot) no', value: '777', validTo: '2012-07-01' },
        { scheme: 'wb_lr_dag', schemeLabel: 'LR dag (plot) no', value: '9999', validTo: null },
      ],
    });
    render(<TitleBlock parts={parts} />);
    const labels = screen.getAllByRole('term').map((e) => e.textContent);
    expect(labels).toEqual(['Mouza', 'LR Dag', 'RS Dag (old)']);
    expect(screen.getByText('Kalpanagar')).toBeInTheDocument();
    expect(screen.getByText('9999')).toBeInTheDocument();
  });

  it('renders a flat by ward, premises and assessee', () => {
    const parts = titleParts({
      kind: 'flat',
      locality: 'Ward 85',
      identifiers: [{ scheme: 'kmc_assessee_no', schemeLabel: 'KMC assessee no', value: '110850100012' }],
    });
    expect(parts).toEqual([
      { label: 'Ward', value: '85' },
      { label: 'Assessee', value: '110850100012' },
    ]);
  });
});
