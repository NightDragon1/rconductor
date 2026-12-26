// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { Fragment, type HTMLAttributes, type ReactNode } from 'react';
import { cn } from '@/lib/utils';

export interface Column<T> {
  key: string;
  header: ReactNode;
  cell: (row: T) => ReactNode;
  className?: string;
}

// Attributes of a row: its marks (aria-selected, data-testid, id) and
// classes added to the line between the rows.
export type RowProps = HTMLAttributes<HTMLTableRowElement> & { 'data-testid'?: string };

// A cell: as roomy as a phone needs below lg, rows of about 30 px from lg.
const cell = 'px-3 py-2 lg:py-1';
// A button inside a row of a DataTable.
export const rowButton = 'lg:h-6 lg:min-h-6 lg:px-2';

// actionsColumn is the last column of a table (FB-24, D-302): fixed in
// width, aligned right and never wrapped; it shows at most the main action
// of a row as a button, everything else in a RowMenu.
export function actionsColumn<T>(header: ReactNode, cell: (row: T) => ReactNode): Column<T> {
  return { key: 'actions', header, cell, className: 'w-44 whitespace-nowrap text-right' };
}

// DataTable is the table of a page (FB-14): framed, headers small and
// grey, a line between the rows; a wide table scrolls sideways in its
// frame. Without rows it shows empty instead of the table. rowProps marks
// a row; detail gives a row an extra line below it over all columns.
export function DataTable<T>({
  label,
  columns,
  rows,
  rowKey,
  empty,
  rowProps,
  detail,
}: {
  label: string;
  columns: Column<T>[];
  rows: T[];
  rowKey: (row: T) => string;
  empty?: ReactNode;
  rowProps?: (row: T) => RowProps;
  detail?: (row: T) => ReactNode;
}) {
  if (rows.length === 0 && empty) return <p className="text-body text-muted">{empty}</p>;
  return (
    <div data-scrolls className="overflow-x-auto rounded-lg border border-border bg-surface">
      <table aria-label={label} className="w-full text-body">
        <thead>
          <tr className="text-left text-hint text-muted">
            {columns.map((c) => (
              <th key={c.key} scope="col" className={cn(cell, 'font-medium', c.className)}>
                {c.header}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {rows.map((row) => {
            const props = rowProps?.(row) ?? {};
            const more = detail?.(row);
            return (
              <Fragment key={rowKey(row)}>
                <tr {...props} className={cn('border-t border-border', props.className)}>
                  {columns.map((c) => (
                    <td key={c.key} className={cn(cell, 'align-top', c.className)}>
                      {c.cell(row)}
                    </td>
                  ))}
                </tr>
                {more && (
                  <tr>
                    <td colSpan={columns.length} className="px-3 pb-2">
                      {more}
                    </td>
                  </tr>
                )}
              </Fragment>
            );
          })}
        </tbody>
      </table>
    </div>
  );
}
