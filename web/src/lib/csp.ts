/**
 * Content-Security-Policy for a page response. Scripts need the per-request
 * nonce ('strict-dynamic' lets Next's own chunks load). Styles allow inline
 * because Radix positions popovers with style attributes, which nonces cannot
 * cover; style injection cannot run script.
 */
export function buildCsp(nonce: string, opts: { dev: boolean; supabaseUrl: string }): string {
  const connect = ["'self'", opts.supabaseUrl].filter(Boolean).join(' ');
  const directives = [
    "default-src 'self'",
    `script-src 'self' 'nonce-${nonce}' 'strict-dynamic'${opts.dev ? " 'unsafe-eval'" : ''}`,
    "style-src 'self' 'unsafe-inline'",
    "img-src 'self' blob: data:",
    "font-src 'self'",
    `connect-src ${connect}${opts.dev ? ' ws:' : ''}`,
    "worker-src 'self' blob:",
    "object-src 'none'",
    "base-uri 'self'",
    "form-action 'self'",
    "frame-ancestors 'none'",
    "frame-src 'self'",
    ...(opts.dev ? [] : ['upgrade-insecure-requests']),
  ];
  return directives.join('; ');
}
