// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { useTranslation } from 'react-i18next';
import { ForeignText } from '@/components/ForeignText';
import type { Suggestion } from '@/lib/commandinput';
import { usePhone } from '@/lib/phone';
import { cn } from '@/lib/utils';

// Suggestions is the list above the input (CMD-015); with wide it also says
// what the commands do.
export function Suggestions({
  list,
  marked,
  onTake,
  wide = false,
}: {
  list: Suggestion[];
  marked: number;
  onTake: (s: Suggestion) => void;
  wide?: boolean;
}) {
  const { t } = useTranslation();
  const phone = usePhone();
  return (
    <ul
      aria-label={t('console.suggestions')}
      className={cn(
        wide ? 'w-120' : 'w-75',
        'absolute bottom-full left-0 z-10 mb-2 max-md:max-w-full overflow-hidden rounded-lg border border-control bg-surface py-1 shadow-lg max-md:static max-md:w-full max-md:shadow-none',
      )}
    >
      {list.map((s, i) => (
        <li key={`${s.kind}:${s.value}:${s.label}`}>
          <button
            type="button"
            aria-current={i === marked || undefined}
            className={cn(
              'flex min-h-8 w-full items-center gap-3 px-3 text-left text-[13px] max-md:min-h-11 max-md:text-body',
              i === marked && 'bg-surface-raised',
            )}
            // The input keeps the focus.
            onMouseDown={(e) => {
              e.preventDefault();
              onTake(s);
            }}
          >
            <span className={cn('min-w-0 font-mono wrap-anywhere', !wide && 'flex-1')}>
              <ForeignText text={s.label} />
              {s.id && (
                <span className="ml-2 text-hint text-muted">
                  <ForeignText text={s.id} />
                </span>
              )}
            </span>
            {wide && (
              <span className="min-w-0 flex-1 truncate text-muted">
                <ForeignText text={s.description ?? ''} />
              </span>
            )}
            {phone && s.ping !== undefined && (
              <span className="text-hint text-muted">{t('console.ping', { ms: s.ping })}</span>
            )}
            {i === marked && (
              <span className="text-hint text-muted max-md:hidden">{t('console.tab')}</span>
            )}
          </button>
        </li>
      ))}
    </ul>
  );
}
