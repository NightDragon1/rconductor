// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import type { ReactNode } from 'react';
import { cn } from '@/lib/utils';

// AuthFrame is the frame of a page outside the shell (FB-14): sign-in,
// invitation, recovery, forced password change and setup of the second
// factor. One card in the middle with the page title and the content;
// above may stand the logo, below the about line.
export function AuthFrame({
  title,
  description,
  wide = false,
  above,
  below,
  children,
}: {
  title: ReactNode;
  description?: ReactNode;
  wide?: boolean;
  above?: ReactNode;
  below?: ReactNode;
  children: ReactNode;
}) {
  return (
    <main className="flex min-h-full flex-col items-center justify-center gap-section p-4">
      {above}
      <div
        className={cn(
          'flex w-full flex-col gap-stack rounded-lg border border-border bg-surface p-card',
          wide ? 'max-w-md' : 'max-w-sm',
        )}
      >
        <div className="flex flex-col">
          <h1 className="text-page-title font-semibold">{title}</h1>
          {description && <p className="text-body text-muted">{description}</p>}
        </div>
        {children}
      </div>
      {below}
    </main>
  );
}

// FormError is the refusal of a form, read out when it appears.
export function FormError({ text }: { text: string }) {
  if (!text) return null;
  return (
    <p role="alert" className="text-body text-danger">
      {text}
    </p>
  );
}
