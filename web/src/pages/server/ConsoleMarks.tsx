// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { useTranslation } from 'react-i18next';
import { MARK_GAP, type Mark } from '@/lib/console';
import { usePhone } from '@/lib/phone';
import { cn } from '@/lib/utils';

// ConsoleMarks shows on the scroll bar where the commands are, failed ones
// red (CMD-013). A click goes there; on a phone the marks are only shown.
// Everywhere else the bar below takes the pointer.
export function ConsoleMarks({
  marks,
  onJump,
}: {
  marks: Mark[];
  onJump: (index: number) => void;
}) {
  const { t } = useTranslation();
  const phone = usePhone();
  const place = (m: Mark) => ({
    className: 'absolute right-0 flex w-3 items-center justify-center',
    style: { top: m.top, height: MARK_GAP },
    'data-tone': m.error ? 'error' : undefined,
  });
  const line = (m: Mark) => (
    <span className={cn('h-[3px] w-2.5', m.error ? 'bg-danger' : 'bg-control')} />
  );
  if (phone) {
    return (
      <div aria-hidden data-marks="" className="pointer-events-none absolute inset-y-0 right-0 w-3">
        {marks.map((m) => (
          <span key={m.index} {...place(m)}>
            {line(m)}
          </span>
        ))}
      </div>
    );
  }
  return (
    <nav
      aria-label={t('console.timeline')}
      className="pointer-events-none absolute inset-y-0 right-0 w-3 *:pointer-events-auto"
    >
      {marks.map((m) => (
        <button
          key={m.index}
          type="button"
          aria-label={t('console.jump', { what: m.command })}
          title={m.command}
          onClick={() => onJump(m.index)}
          {...place(m)}
        >
          {line(m)}
        </button>
      ))}
    </nav>
  );
}
