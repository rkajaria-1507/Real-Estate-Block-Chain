import { Inter_Tight, JetBrains_Mono, Newsreader } from 'next/font/google';

export const display = Newsreader({
  subsets: ['latin'],
  variable: '--font-newsreader',
  axes: ['opsz'],
  style: ['normal', 'italic'],
  display: 'swap',
});

export const sans = Inter_Tight({ subsets: ['latin'], variable: '--font-inter-tight', display: 'swap' });

export const mono = JetBrains_Mono({ subsets: ['latin'], variable: '--font-jetbrains', display: 'swap' });
