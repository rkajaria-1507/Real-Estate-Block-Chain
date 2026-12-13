import type { MetadataRoute } from 'next';

export default function robots(): MetadataRoute.Robots {
  return {
    rules: [
      {
        userAgent: '*',
        allow: '/',
        disallow: [
          '/desk',
          '/properties',
          '/documents',
          '/uploads',
          '/requests',
          '/review',
          '/sourcing',
          '/ledger',
          '/organisations',
          '/access-requests',
          '/settings',
          '/join',
          '/api',
        ],
      },
    ],
  };
}
