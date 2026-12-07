import path from 'node:path';
import type { NextConfig } from 'next';

const basePath = process.env.PROJECT_CREATOR_BASE_PATH ?? '';
const config: NextConfig = {
  basePath,
  env: {
    NEXT_PUBLIC_PROJECT_CREATOR_BASE_PATH: basePath,
    NEXT_PUBLIC_PROJECT_CREATOR_BFF_CSRF: process.env.PROJECT_CREATOR_BFF_CSRF ?? '',
  },
  output: 'standalone',
  outputFileTracingRoot: path.resolve(process.cwd(), '..'),
  turbopack: { root: path.resolve(process.cwd(), '..') },
};
export default config;
