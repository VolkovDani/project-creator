import Link from 'next/link';
import type { ComponentProps, ReactNode } from 'react';
import styles from './material.module.css';

type Action = { variant?: 'filled' | 'outlined' };

function actionClass(variant: Action['variant'], className?: string) {
  return [styles.action, variant === 'outlined' ? styles.outlined : styles.filled, className]
    .filter(Boolean)
    .join(' ');
}

export function Button({
  variant,
  className,
  type = 'button',
  ...props
}: ComponentProps<'button'> & Action) {
  return <button type={type} className={actionClass(variant, className)} {...props} />;
}

export function ButtonLink({ variant, className, ...props }: ComponentProps<typeof Link> & Action) {
  return <Link className={actionClass(variant, className)} {...props} />;
}

export function Card({
  as: Tag = 'article',
  className,
  children,
}: {
  as?: 'article' | 'section';
  className?: string;
  children: ReactNode;
}) {
  return <Tag className={[styles.card, className].filter(Boolean).join(' ')}>{children}</Tag>;
}

export function SegmentedButtons<T extends string>({
  label,
  value,
  options,
  onChange,
}: {
  label: string;
  value: T;
  options: readonly { value: T; label: string }[];
  onChange: (value: T) => void;
}) {
  return (
    <fieldset className={styles.segments} aria-label={label}>
      {options.map((option) => (
        <button
          key={option.value}
          type="button"
          aria-pressed={option.value === value}
          onClick={() => onChange(option.value)}
        >
          {option.label}
        </button>
      ))}
    </fieldset>
  );
}

export function TextField({
  label,
  error,
  multiline,
  onChange,
  ...props
}: {
  id: string;
  label: string;
  error?: string;
  value: string;
  required?: boolean;
  disabled?: boolean;
  multiline?: boolean;
  onChange: (value: string) => void;
}) {
  const errorId = error ? `${props.id}-error` : undefined;
  const control = {
    ...props,
    'aria-invalid': Boolean(error),
    'aria-describedby': errorId,
    onChange: (event: React.ChangeEvent<HTMLInputElement | HTMLTextAreaElement>) =>
      onChange(event.currentTarget.value),
  };
  return (
    <div className={styles.field}>
      <label htmlFor={props.id}>{label}</label>
      {multiline ? <textarea {...control} /> : <input {...control} />}
      {error && (
        <span role="alert" id={errorId}>
          {error}
        </span>
      )}
    </div>
  );
}
