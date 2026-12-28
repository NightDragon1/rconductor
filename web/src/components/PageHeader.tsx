// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import type { ReactNode } from 'react';
import { cn } from '@/lib/utils';

// PageHeader is the one head of every page (FB-13, FB-14): the title row
// with the actions on the right, one line of description in grey and the
// place of the tab bar. Texts of the interface are never cut (D-329): they
// fit their line on a desktop, so the tab bar stands at one height on every
// tab and page, and wrap where the view is narrower. A title or description
// with names people gave comes with its full text: it is cut from md on and
// keeps the full text in the title attribute; on a phone it wraps (FB-26).
// Further lines (counts, notes) follow below the tab bar.
export function PageHeader({
  title,
  titleText,
  description,
  descriptionText,
  actions,
  tabs,
  children,
}: {
  title: ReactNode;
  // The full title as text, when it holds a name.
  titleText?: string;
  description: ReactNode;
  // The full description as text, when it holds names.
  descriptionText?: string;
  actions?: ReactNode;
  tabs?: ReactNode;
  children?: ReactNode;
}) {
  return (
    <div className="flex flex-col">
      <div className="flex min-h-head-title items-center justify-between gap-3 max-md:flex-wrap">
        <h1
          title={titleText}
          className={cn('min-w-0 text-page-title font-semibold', titleText && 'truncate')}
        >
          {title}
        </h1>
        {actions && <div className="flex shrink-0 items-center gap-2">{actions}</div>}
      </div>
      <div
        data-page-description
        title={descriptionText}
        className={cn(
          'min-h-head-line text-body text-muted max-md:wrap-anywhere',
          descriptionText && 'md:truncate',
        )}
      >
        {description}
      </div>
      <div data-page-tabs className="not-empty:pt-head-tabs">
        {tabs}
      </div>
      {children && <div className="mt-2 flex flex-col gap-1">{children}</div>}
    </div>
  );
}
