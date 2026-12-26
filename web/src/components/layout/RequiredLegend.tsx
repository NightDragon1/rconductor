// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { useTranslation } from 'react-i18next';

// RequiredLegend explains the red * of required fields (FB-14): once per
// form, "* required".
export function RequiredLegend() {
  const { t } = useTranslation();
  return (
    <p className="text-hint text-muted">
      <span aria-hidden className="mr-0.5 text-danger">
        *
      </span>
      {t('layout.required')}
    </p>
  );
}
