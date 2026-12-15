// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { useId, type ReactNode } from 'react';
import { cn } from '@/lib/utils';

// Section is the card of a page (FB-14): a framed surface with an
// optional heading, a grey line below it and actions on the right; the
// heading names the region for screen readers.
export function Section({
  title,
  description,
  actions,
  level = 2,
  className,
  children,
}: {
  title?: ReactNode;
  description?: ReactNode;
  actions?: ReactNode;
  // The heading level: 3 for a card below a heading of its own.
  level?: 2 | 3;
  className?: string;
  children: ReactNode;
}) {
  const id = useId();
  const Heading = level === 3 ? 'h3' : 'h2';
  return (
    <section
      aria-labelledby={title ? id : undefined}
      className={cn(
        'flex flex-col gap-stack rounded-lg border border-border bg-surface p-card',
        className,
      )}
    >
      {(title || actions) && (
        <div className="flex flex-wrap items-start justify-between gap-3">
          <div className="flex min-w-0 flex-col">
            {title && (
              <Heading id={id} className="text-section-title font-semibold">
                {title}
              </Heading>
            )}
            {description && <p className="text-body text-muted">{description}</p>}
          </div>
          {actions && <div className="flex shrink-0 flex-wrap gap-2">{actions}</div>}
        </div>
      )}
      {children}
    </section>
  );
}
