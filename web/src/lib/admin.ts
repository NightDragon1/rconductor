// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import type { TFunction } from 'i18next';
import type { CommandListEntry } from '@/api/users';
import { codeText, detailText, type Refusal } from './problem';

// Reason codes with their own text (Design 3.5).
const known = [
  'forbidden',
  'not_found',
  'invalid',
  'rate_limited',
  'busy',
  'conflict',
  'container_bound',
  'own_totp_required',
];

// reasonText names a refusal by the text of its code (NFR-007). Without a
// known one an input refused as invalid shows the backend's detail in
// plain text (UI-016) and every other reason keeps its fixed text, so nothing tells about objects outside the caller's scope.
export function reasonText(t: TFunction, r?: string | Refusal): string {
  const p = typeof r === 'object' ? r : { reason: r };
  const { reason } = p;
  const text = reason === 'invalid' ? detailText(t, p) : codeText(t, p);
  if (text) return text;
  return t(known.includes(reason ?? '') ? `admin.reason.${reason}` : 'admin.reason.other');
}

// lockedOk: at least one command of a list stays locked for supporters
// (ROLE-007); the backend refuses the list otherwise.
export const lockedOk = (entries: CommandListEntry[]) =>
  entries.length === 0 || entries.some((e) => !e.passable);
