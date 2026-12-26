// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { useTranslation } from 'react-i18next';
import { Button } from '@/components/ui/button';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import { cn } from '@/lib/utils';
import { rowButton } from './DataTable';

export interface RowMenuItem {
  label: string;
  onSelect: () => void;
  // danger marks a destructive action; its confirmation stays the caller's.
  danger?: boolean;
  disabled?: boolean;
}

// RowMenu holds every action of a table row beside its main one (FB-24,
// D-302): a button "···" named "More actions" with a menu after ARIA
// (arrow keys, Enter, Escape; the focus returns to the button).
export function RowMenu({ items, label }: { items: RowMenuItem[]; label?: string }) {
  const { t } = useTranslation();
  if (items.length === 0) return null;
  return (
    <DropdownMenu modal={false}>
      <DropdownMenuTrigger asChild>
        <Button
          type="button"
          variant="quiet"
          size="sm"
          className={cn(rowButton, 'tracking-widest')}
          aria-label={label ?? t('app.moreActions')}
        >
          ···
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent>
        {items.map((i) => (
          <DropdownMenuItem
            key={i.label}
            disabled={i.disabled}
            className={cn(i.danger && 'text-danger')}
            onSelect={i.onSelect}
          >
            {i.label}
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
