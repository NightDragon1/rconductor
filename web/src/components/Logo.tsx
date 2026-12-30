// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { useTranslation } from 'react-i18next';
import logoLight from '@/assets/logo/logo.svg';
import logoDark from '@/assets/logo/logo-dark.svg';
import markDark from '@/assets/logo/mark.svg';
import markLight from '@/assets/logo/mark-light.svg';
import { cn } from '@/lib/utils';

// Logo shows the project logo (UI-023), made by scripts/logo.sh from
// assets/logo. The word mark and the mark alone come in a variant per
// design, so the gradient keeps 3:1 on the surfaces of each (UI-001);
// index.css shows the one of the current design.
export function Logo({ className, markOnly = false }: { className?: string; markOnly?: boolean }) {
  const { t } = useTranslation();
  if (markOnly) {
    return (
      <>
        <img src={markLight} alt={t('app.mark')} className={cn('logo-light size-9', className)} />
        <img src={markDark} alt={t('app.mark')} className={cn('logo-dark size-9', className)} />
      </>
    );
  }
  return (
    <>
      <img
        src={logoLight}
        alt={t('app.logo')}
        className={cn('logo-light h-12 w-auto', className)}
      />
      <img src={logoDark} alt={t('app.logo')} className={cn('logo-dark h-12 w-auto', className)} />
    </>
  );
}

// WordMark is the full word mark of the sidebar (UI-029): the mark and the
// name beside it as text; only "RCON" has the gradient of the logo. The
// head of a phone has the small one, without the name of the organisation.
export function WordMark({ small = false }: { small?: boolean }) {
  const { t } = useTranslation();
  const name = (
    <>
      <span className="logo-gradient">{t('app.nameStart')}</span>
      {t('app.nameEnd')}
    </>
  );
  if (small) {
    return (
      <span className="flex items-center gap-2">
        <img src={markLight} alt="" className="logo-light size-7" />
        <img src={markDark} alt="" className="logo-dark size-7" />
        <span className="text-section-title font-semibold">{name}</span>
      </span>
    );
  }
  return (
    <span role="img" aria-label={t('app.logo')} className="flex items-center gap-2.5">
      <img src={markLight} alt="" className="logo-light size-11" />
      <img src={markDark} alt="" className="logo-dark size-11" />
      <span className="flex flex-col">
        <span className="text-body leading-[18px] font-medium text-muted">{t('app.org')}</span>
        <span className="text-[23px] leading-[26px] font-semibold">{name}</span>
      </span>
    </span>
  );
}
