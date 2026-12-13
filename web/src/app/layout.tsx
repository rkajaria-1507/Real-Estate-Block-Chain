import type { Metadata, Viewport } from 'next';
import { headers } from 'next/headers';
import type { ReactNode } from 'react';
import { brand } from '@/config/brand';
import { display, mono, sans } from './fonts';
import './globals.css';

export const metadata: Metadata = {
  title: { default: `${brand.name} · Property records for West Bengal`, template: `%s · ${brand.name}` },
  description: brand.promise,
  applicationName: brand.name,
  formatDetection: { telephone: false, email: false, address: false },
};

export const viewport: Viewport = {
  themeColor: [
    { media: '(prefers-color-scheme: light)', color: '#f7f5f0' },
    { media: '(prefers-color-scheme: dark)', color: '#131416' },
  ],
};

export default async function RootLayout({ children }: { children: ReactNode }) {
  // Reading the request makes every page render per request, which is what
  // lets Next stamp the CSP nonce from proxy.ts onto its scripts.
  await headers();
  return (
    <html lang="en-IN" className={`${display.variable} ${sans.variable} ${mono.variable}`}>
      <body className="bg-paper text-ink min-h-dvh">
        <a
          href="#main"
          className="bg-brand text-on-brand sr-only z-[100] rounded-md px-4 py-2 focus:not-sr-only focus:fixed focus:top-3 focus:left-3"
        >
          Skip to content
        </a>
        {children}
      </body>
    </html>
  );
}
