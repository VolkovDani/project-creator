import { useEffect, useId, useRef, useState } from 'react';
import { fieldErrorMessage, type Locale, t } from '../../../../../lib/i18n';
import type { GitLabReviewsQuery, StartGitLabReviewMutation } from '../../../../../lib/ui';
import { useCapabilities } from '../../../../components/Access';
import styles from './review.module.css';

type Page = GitLabReviewsQuery['gitLabReviews'];
export type Review = Page['items'][number];
export type Summary = Omit<Page, 'items' | 'pageInfo'>;
export type Project = { projectId: string; locale: Locale };
export const gitLabTag = (projectId: string) => `project:${projectId}:gitlab`;

export function useReviewPermissions(admin: boolean) {
  const { canEdit, canManage, gateway, systemAdmin } = useCapabilities();
  const manage = admin && canManage && canEdit;
  return { manage, canEdit, connect: manage && (!gateway || systemAdmin) };
}

export function useAction(locale: Locale) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  async function submit(
    action: () => Promise<StartGitLabReviewMutation['startGitLabReview']>,
    success?: () => void,
  ) {
    if (busy) return;
    setBusy(true);
    setError('');
    try {
      const result = await action();
      if (result.fieldErrors.length)
        setError(result.fieldErrors.map((e) => fieldErrorMessage(locale, e)).join(' '));
      else if (result.status !== 'ok' && result.status !== 'started')
        setError(t(locale, `gitlab.action.${result.status}`));
      else success?.();
    } catch {
      setError(t(locale, 'gitlab.action.failed'));
    } finally {
      setBusy(false);
    }
  }
  return { busy, error, submit };
}

export function useSearch() {
  const [value, setValue] = useState('');
  // Never reuse a previous filter's result after a change of access.
  const visit = useId();
  const [{ search, filter, revision }, setScope] = useState({
    search: '',
    filter: '',
    revision: 0,
  });
  useEffect(() => {
    if (value.trim() === search) return;
    const timer = setTimeout(
      () => setScope((prev) => ({ ...prev, search: value.trim(), revision: prev.revision + 1 })),
      300,
    );
    return () => clearTimeout(timer);
  }, [value, search]);
  function setFilter(next: string) {
    setScope((prev) => ({ search: value.trim(), filter: next, revision: prev.revision + 1 }));
  }
  return { value, setValue, search, filter, setFilter, identity: `${visit}-${revision}` };
}

export function Search({
  label,
  value,
  setValue,
}: {
  label: string;
  value: string;
  setValue: (value: string) => void;
}) {
  return (
    <div className={styles.search}>
      <Icon name="search" />
      <input
        type="search"
        aria-label={label}
        placeholder={label}
        value={value}
        onChange={(event) => setValue(event.target.value)}
      />
    </div>
  );
}

export function timestamp(locale: Locale, value: string) {
  const date = new Date(value);
  return Number.isNaN(date.valueOf())
    ? value
    : date.toLocaleString(locale, { dateStyle: 'medium', timeStyle: 'short' });
}

export function sourceURL(url: string) {
  const target = URL.parse(url);
  if (
    !target ||
    !['https:', 'http:'].includes(target.protocol) ||
    target.username ||
    target.password
  )
    return;
  return target;
}

export function Source({ url, label }: { url: string; label: string }) {
  const target = sourceURL(url);
  if (!target) return label;
  return (
    <a href={target.href} target="_blank" rel="noopener noreferrer">
      {label}
    </a>
  );
}

export function issueName({ issue, url }: Pick<Review, 'issue' | 'url'>) {
  return sourceURL(url)?.pathname.match(/^\/(.+)\/-\/issues\/\d+/)?.[1] || issue.split('#')[0];
}

export function AutoFocusTitle({ title }: { title: string }) {
  const ref = useRef<HTMLHeadingElement>(null);
  useEffect(() => ref.current?.focus(), []);
  return (
    <h2 tabIndex={-1} ref={ref}>
      {title}
    </h2>
  );
}

const paths = {
  run: 'M6 4Q6 2 8 3L21 11Q22 12 21 13L8 21Q6 22 6 20Z',
  sources:
    'M3 7H6M12 7H21M3 17H12M18 17H21M6 7a3 3 0 1 0 6 0a3 3 0 1 0 -6 0M12 17a3 3 0 1 0 6 0a3 3 0 1 0 -6 0',
  back: 'M20 12H4M11 5L4 12L11 19',
  issue: 'M2 12a10 10 0 1 0 20 0a10 10 0 1 0 -20 0M11 12a1 1 0 1 0 2 0a1 1 0 1 0 -2 0',
  check: 'M2 12a10 10 0 1 0 20 0a10 10 0 1 0 -20 0M8 12l3 3l5 -6',
  collision: 'M10.5 4Q12 1 13.5 4L22 19Q23 21 21 21H3Q1 21 2 19ZM12 10V14M12 17V17.1',
  proposal: 'M12 21H4V3H14L19 8V12M13 3V9H19M15 18H23M19 14V22',
  search: 'M3 10a7.5 7.5 0 1 0 15 0a7.5 7.5 0 1 0 -15 0M16 16L22 22',
  filter: 'M2 5H22M6 12H18M10 19H14',
  moon: 'M20 14A9 9 0 1 1 10 3A8 8 0 0 0 20 14Z',
  comment: 'M2 4H22V18H8L2 22ZM8 11H16M12 7V15',
  add: 'M4 12H20M12 4V20',
  link: 'M9 7H7a5 5 0 0 0 0 10H9M15 7H17a5 5 0 0 1 0 10H15M8 12H16',
  reject: 'M6 6L18 18M6 18L18 6',
  trash: 'M3 6H21M9 6V3H15V6M5 6L6 21H18L19 6M10 10V17M14 10V17',
  preview: 'M2 12Q12 -3 22 12Q12 27 2 12ZM9 12a3 3 0 1 0 6 0a3 3 0 1 0 -6 0',
};

export function Icon({ name }: { name: keyof typeof paths }) {
  return (
    <svg
      aria-hidden="true"
      focusable="false"
      width="16"
      height="16"
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.7"
      strokeLinecap="round"
      strokeLinejoin="round"
    >
      <path d={paths[name]} />
    </svg>
  );
}
