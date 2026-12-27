// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { ApiError } from '@/api/client';
import type { Say } from './message';

// confirmProblem names the cause of a refused confirmation (D-213), or
// null if the refusal has another cause.
export function confirmProblem(e: unknown): Say | null {
  if (!(e instanceof ApiError)) return null;
  switch (e.problem?.reason) {
    case 'password_wrong':
      return (t) => t('passwordConfirm.passwordWrong');
    case 'code_wrong':
      return (t) => t('passwordConfirm.codeWrong');
    case 'code_used':
      return (t) => t('passwordConfirm.codeUsed');
    case 'rate_limited': {
      const count = Math.max(1, Math.ceil((e.retryAfter ?? 60) / 60));
      return (t) => t('passwordConfirm.tooMany', { count });
    }
  }
  return null;
}
