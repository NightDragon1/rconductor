// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import type { LucideIcon } from 'lucide-react';
import type { ButtonHTMLAttributes } from 'react';
import { Button } from '@/components/ui/button';

// ToolButton is a tool beside the input of the console: a symbol, its name
// in the hint (Design 11.1).
export function ToolButton({
  icon: Icon,
  label,
  title = label,
  ...props
}: { icon: LucideIcon; label: string } & ButtonHTMLAttributes<HTMLButtonElement>) {
  return (
    <Button
      type="button"
      variant="secondary"
      size="icon"
      className="shrink-0 bg-transparent md:size-10 md:min-h-10"
      aria-label={label}
      title={title}
      {...props}
    >
      <Icon aria-hidden size={18} />
    </Button>
  );
}
