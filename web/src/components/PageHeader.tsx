// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import type { ReactNode } from 'react';

// PageHeader is the one head of every page (FB-13, FB-14): the title row
// with the actions on the right, one line of description in grey and the
// place of the tab bar. Title row and description have a fixed height; a
// longer text ends in an ellipsis and keeps its full text in the title
// attribute, so the tab bar stands at one height on every tab and page.
// On a phone the description wraps and shows in full (FB-26).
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
  // The full title as text, when title is not a string.
  titleText?: string;
  description: ReactNode;
  // The full description as text, when description is not a string.
  descriptionText?: string;
  actions?: ReactNode;
  tabs?: ReactNode;
  children?: ReactNode;
}) {
  const text = (node: ReactNode, full?: string) =>
    full ?? (typeof node === 'string' ? node : undefined);
  return (
    <div className="flex flex-col">
      <div className="flex h-head-title items-center justify-between gap-3">
        <h1
          title={text(title, titleText)}
          className="min-w-0 truncate text-page-title font-semibold"
        >
          {title}
        </h1>
        {actions && <div className="flex shrink-0 items-center gap-2">{actions}</div>}
      </div>
      <div
        data-page-description
        title={text(description, descriptionText)}
        className="text-body text-muted max-md:wrap-anywhere md:h-head-line md:truncate"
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
