export function publicPath(path: string) {
  return `${process.env.NEXT_PUBLIC_PROJECT_CREATOR_BASE_PATH ?? ''}${path}`;
}
