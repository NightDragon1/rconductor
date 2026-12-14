// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import type { TFunction } from 'i18next';
import { ApiError } from '@/api/client';

// confirmProblem names the cause of a refused confirmation (D-213), or
// null if the refusal has another cause.
export function confirmProblem(t: TFunction, e: unknown): string | null {
  if (!(e instanceof ApiError)) return null;
  switch (e.problem?.reason) {
    case 'password_wrong':
      return t('passwordConfirm.passwordWrong');
    case 'code_wrong':
      return t('passwordConfirm.codeWrong');
    case 'code_used':
      return t('passwordConfirm.codeUsed');
    case 'rate_limited':
      return t('passwordConfirm.tooMany', {
        count: Math.max(1, Math.ceil((e.retryAfter ?? 60) / 60)),
      });
  }
  return null;
}
