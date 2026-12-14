'use client';

export default function GlobalError({ reset }: { error: Error & { digest?: string }; reset: () => void }) {
  return (
    <html lang="en-IN">
      <body
        style={{
          fontFamily: 'system-ui, sans-serif',
          padding: '3rem',
          background: '#f7f5f0',
          color: '#17181b',
        }}
      >
        <h1>Dalil could not load.</h1>
        <p>Please try again in a minute.</p>
        <button type="button" onClick={reset}>
          Try again
        </button>
      </body>
    </html>
  );
}
