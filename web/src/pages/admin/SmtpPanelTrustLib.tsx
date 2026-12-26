// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import type { TFunction } from 'i18next';
import type { components } from '@/api/schema';

export type SMTP = components['schemas']['SMTPSettings'];
export type Cert = components['schemas']['CertInfo'];
export type TestResult = components['schemas']['SMTPTestResult'];

// Choice is the option of the trust section; upload and url both store a
// root CA and save as trust ca (D-210).
export type Choice = 'public' | 'upload' | 'url' | 'pin';
export const choiceOf = (s: SMTP): Choice =>
  s.trust === 'ca' ? 'upload' : s.trust === 'pin' ? 'pin' : 'public';
export const trustOf = (c: Choice): NonNullable<SMTP['trust']> =>
  c === 'upload' || c === 'url' ? 'ca' : c;

// failText names why a mail or probe failed, with the issuer, the port or
// the fingerprint where the panel knows them (FB-2).
export function failText(t: TFunction, r: TestResult): string {
  switch (r.category) {
    case 'untrusted':
      return t('smtp.failed.untrusted', { issuer: r.cert?.issuer ?? '' });
    case 'no_starttls':
      return t('smtp.failed.no_starttls', { port: r.port ?? '' });
    default:
      return t(`smtp.failed.${r.category ?? 'connect'}`);
  }
}
