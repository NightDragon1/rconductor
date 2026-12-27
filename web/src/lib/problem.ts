// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import type { TFunction } from 'i18next';

// Refusal is what a refused request or a refused server of several says
// (Problem, MultiCommandItem).
export interface Refusal {
  reason?: string;
  code?: string;
  params?: Record<string, unknown>;
  detail?: string;
}

// codeText is the text of a refusal's code in the chosen language, or ''
// for a code this interface does not know (NFR-007).
export const codeText = (t: TFunction, p?: Refusal): string =>
  p?.code ? t(`error.${p.code}`, { ...p.params, defaultValue: '' }) : '';

// detailText is the text of its code, else the English one of the backend.
export const detailText = (t: TFunction, p?: Refusal): string =>
  codeText(t, p) || (p?.detail?.trim() ?? '');

// noticeText is a system message in the chosen language; one without a
// code or with an unknown one, and every message of a user, as it was
// written (D-339).
export const noticeText = (
  t: TFunction,
  m: { code?: string; params?: Record<string, unknown>; text: string },
): string => (m.code && t(m.code, { ...m.params, defaultValue: '' })) || m.text;

// effectText is an effect of a preview, by its code or else its kind.
export const effectText = (
  t: TFunction,
  e: { kind: string; code?: string; params?: Record<string, unknown>; text: string },
): string => noticeText(t, { ...e, code: e.code ?? (e.params && `effect.${e.kind}`) });
