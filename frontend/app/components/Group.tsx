'use client';
import { useEffect, useState } from 'react';
import { type GroupHeader, GroupSummary } from './GroupSummary';

export default function Group({
  id,
  anchorId,
  title,
  label,
  icon,
  badge,
  tone,
  children,
  defaultOpen = true,
  lazy = false,
  onOpenChange,
}: GroupHeader & {
  id: string;
  anchorId?: string;
  title: string;
  label?: string;
  children: React.ReactNode;
  defaultOpen?: boolean;
  lazy?: boolean;
  onOpenChange?: (open: boolean) => void;
}) {
  const [open, setOpen] = useState(defaultOpen);
  const [restored, setRestored] = useState(false);
  useEffect(() => {
    try {
      const saved = sessionStorage.getItem(`group:${id}`);
      setOpen(saved === null ? defaultOpen : saved === 'true');
    } catch {}
    setRestored(true);
  }, [id, defaultOpen]);
  useEffect(() => {
    if (restored) onOpenChange?.(open);
  }, [open, restored, onOpenChange]);
  return (
    <details
      id={anchorId}
      className="data-group"
      open={open}
      data-restored={String(restored)}
      aria-label={label ?? title}
      onToggle={(event) => {
        const value = event.currentTarget.open;
        setOpen(value);
        if (restored)
          try {
            sessionStorage.setItem(`group:${id}`, String(value));
          } catch {}
      }}
    >
      <GroupSummary heading icon={icon} badge={badge} tone={tone}>
        {title}
      </GroupSummary>
      {(!lazy || (restored && open)) && children}
    </details>
  );
}
