import { Seal } from '@/components/ui/seal';
import { TitleBlock } from '@/components/ui/title-block';

const rows = [
  {
    date: '14 Mar 2019',
    title: 'Deed of conveyance',
    source: 'Registered at ADSR Bidhannagar · certified copy',
    hash: '9c41e0…a7d2f3',
    sealed: true,
  },
  {
    date: '02 Aug 2021',
    title: 'Record of rights (khatian 412)',
    source: 'Banglarbhumi, as of the date shown',
    hash: '51be7a…0c9e14',
    sealed: true,
  },
  {
    date: '11 Nov 2026',
    title: 'Mutation certificate',
    source: 'Uploaded by the owner · in review',
    hash: 'e8f203…4b11d6',
    sealed: false,
  },
];

/** A specimen register page for the home page. The property is invented and labelled so. */
export function RegisterSpecimen() {
  return (
    <figure className="relative">
      <div className="border-rule bg-card rounded-lg border shadow-[0_1px_0_rgb(23_24_27/0.04),0_20px_40px_-24px_rgb(23_24_27/0.25)]">
        <div className="border-rule flex items-center justify-between border-b px-5 py-3">
          <p className="eyebrow">Register · specimen</p>
          <p className="text-ink-muted font-mono text-[0.6875rem]">Invented property, for illustration</p>
        </div>
        <div className="space-y-4 px-5 pt-5">
          <p className="font-display text-xl">Plot at Kalpanagar</p>
          <TitleBlock
            compact
            parts={[
              { label: 'Mouza', value: 'Kalpanagar' },
              { label: 'JL No', value: '999' },
              { label: 'Khatian', value: '412' },
              { label: 'LR Dag', value: '9999' },
            ]}
          />
        </div>
        <ol className="mt-4" aria-label="Specimen documents">
          {rows.map((r) => (
            <li key={r.title} className="border-rule grid grid-cols-[5.75rem_1fr] border-t">
              <div className="border-seal/30 text-ink-muted tabular border-r px-3 py-3.5 text-right font-mono text-[0.6875rem] leading-tight">
                {r.date}
              </div>
              <div className="flex items-start justify-between gap-3 px-4 py-3">
                <div className="min-w-0">
                  <p className="text-ink text-sm font-medium">{r.title}</p>
                  <p className="text-ink-muted text-[0.75rem]">{r.source}</p>
                  <p className="text-ink-muted mt-1 font-mono text-[0.6875rem]">sha256 {r.hash}</p>
                </div>
                {r.sealed ? (
                  <Seal size={30} label="Anchored: a witnessed checkpoint covers this entry" />
                ) : (
                  <Seal size={30} muted label="Not yet anchored" />
                )}
              </div>
            </li>
          ))}
        </ol>
      </div>
      <figcaption className="text-ink-muted mt-3 text-[0.8125rem]">
        The vermilion seal appears once a signed checkpoint covering the entry has been witnessed outside
        Dalil.
      </figcaption>
    </figure>
  );
}
