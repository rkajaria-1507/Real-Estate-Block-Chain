/** The product name lives here so a rename is one line (doc 10). */
export const brand = {
  name: 'Dalil',
  /** দলিল: Bengali for a deed. */
  nameBengali: 'দলিল',
  tagline: 'A record trail for West Bengal property documents.',
  promise:
    'Every document we hold is fingerprinted into a tamper-evident ledger, so anyone can later prove it has not changed since the day it was recorded.',
  supportEmail: 'hello@dalil.app',
  region: 'West Bengal',
} as const;

export type Brand = typeof brand;
