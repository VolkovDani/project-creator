import type { ComponentProps, ReactNode, Ref } from 'react';
import { DesignIcon } from './DesignIcon';

export type GroupHeader = {
  icon?: ComponentProps<typeof DesignIcon>['name'];
  badge?: string | number;
  tone?: 'success' | 'error' | 'neutral';
};

export function GroupSummary({
  children,
  icon = 'info',
  badge,
  tone = 'neutral',
  heading,
  ref,
}: GroupHeader & { children: ReactNode; heading?: boolean; ref?: Ref<HTMLElement> }) {
  const Title = heading ? 'h3' : 'span';
  return (
    <summary ref={ref} className="group-summary">
      <DesignIcon name={icon} />
      <Title className="group-title">{children}</Title>
      {badge != null && (
        <span className="group-badge" data-tone={tone}>
          {badge}
        </span>
      )}
      <DesignIcon name="next" className="group-chevron" />
    </summary>
  );
}
