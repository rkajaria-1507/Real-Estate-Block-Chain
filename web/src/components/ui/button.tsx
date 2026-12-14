import Link from 'next/link';
import type { ComponentProps, ReactNode } from 'react';
import { cn } from './cn';

type Variant = 'primary' | 'secondary' | 'ghost' | 'danger' | 'link';
type Size = 'sm' | 'md' | 'lg';

const base =
  'inline-flex items-center justify-center gap-2 whitespace-nowrap font-medium transition-colors duration-150 ease-[var(--ease-quiet)] disabled:cursor-not-allowed disabled:opacity-55 select-none';
const variants: Record<Variant, string> = {
  primary: 'bg-brand text-on-brand hover:bg-brand-hover rounded-md shadow-hair',
  secondary: 'bg-card text-ink border border-rule-strong hover:bg-card-2 hover:border-ink-muted rounded-md',
  ghost: 'text-ink hover:bg-brand-tint rounded-md',
  danger: 'bg-card text-danger border border-danger/40 hover:bg-danger-tint rounded-md',
  link: 'text-brand underline decoration-brand/30 underline-offset-4 hover:decoration-brand',
};
const sizes: Record<Size, string> = {
  sm: 'h-8 px-3 text-[0.8125rem]',
  md: 'h-10 px-4 text-sm',
  lg: 'h-12 px-6 text-[0.9375rem]',
};

export function buttonClass(variant: Variant = 'primary', size: Size = 'md', extra?: string): string {
  return cn(base, variants[variant], variant === 'link' ? '' : sizes[size], extra);
}

type ButtonProps = ComponentProps<'button'> & { variant?: Variant; size?: Size };

export function Button({
  variant = 'primary',
  size = 'md',
  className,
  type = 'button',
  ...rest
}: ButtonProps) {
  return <button type={type} className={buttonClass(variant, size, className)} {...rest} />;
}

type LinkProps = Omit<ComponentProps<typeof Link>, 'className'> & {
  variant?: Variant;
  size?: Size;
  className?: string;
  children: ReactNode;
};

export function ButtonLink({ variant = 'primary', size = 'md', className, ...rest }: LinkProps) {
  return <Link className={buttonClass(variant, size, className)} {...rest} />;
}
