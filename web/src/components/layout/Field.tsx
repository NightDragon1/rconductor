// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { useId, type ReactNode } from 'react';
import { cn } from '@/lib/utils';

// The props a control of a Field takes: its id for the label, the hint and
// the error it is described by, and its state.
export interface FieldControl {
  id: string;
  'aria-describedby'?: string;
  'aria-invalid'?: true;
  'aria-required'?: true;
}

const widths = {
  short: 'max-w-field-short',
  long: 'max-w-field-long',
  full: '',
} as const;

// Field is a form field (FB-14): label above the control, a hint in grey
// and the error in red below it. A required field has a red * at its label
// and aria-required on the control; RequiredLegend explains the *. width
// limits the field to a short or long value.
export function Field({
  label,
  hint,
  error,
  required = false,
  width = 'full',
  children,
}: {
  label: ReactNode;
  hint?: ReactNode;
  error?: ReactNode;
  required?: boolean;
  width?: keyof typeof widths;
  children: (control: FieldControl) => ReactNode;
}) {
  const id = useId();
  const hintId = `${id}-hint`;
  const errorId = `${id}-error`;
  const describedBy = [hint && hintId, error && errorId].filter(Boolean).join(' ');
  return (
    <div className={cn('flex w-full flex-col gap-field', widths[width])}>
      <label htmlFor={id} className="text-body font-medium text-text">
        {label}
        {required && (
          <span aria-hidden className="ml-0.5 text-danger">
            *
          </span>
        )}
      </label>
      {children({
        id,
        'aria-describedby': describedBy || undefined,
        'aria-invalid': error ? true : undefined,
        'aria-required': required ? true : undefined,
      })}
      {hint && (
        <p id={hintId} className="text-hint text-muted">
          {hint}
        </p>
      )}
      {error && (
        <p id={errorId} className="text-hint text-danger">
          {error}
        </p>
      )}
    </div>
  );
}
