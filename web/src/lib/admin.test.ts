// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import type { TFunction } from 'i18next';
import { describe, expect, it } from 'vitest';
import { reasonText } from './admin';

const t = ((k: string) => `text:${k}`) as unknown as TFunction;

describe('refusal texts (UI-016)', () => {
  it('names a container bound to another server (D-105)', () => {
    expect(reasonText(t, { reason: 'container_bound' })).toBe('text:admin.reason.container_bound');
  });

  it('names the missing own second factor (D-104)', () => {
    expect(reasonText(t, { reason: 'own_totp_required' })).toBe(
      'text:admin.reason.own_totp_required',
    );
  });

  it('shows the detail of an input refused as invalid', () => {
    expect(reasonText(t, { reason: 'invalid', detail: 'a server with this name exists' })).toBe(
      'a server with this name exists',
    );
    expect(
      reasonText(t, { id: 'x', ok: false, reason: 'invalid', detail: ' padded ' } as never),
    ).toBe('padded');
  });

  it('keeps the fixed text without a detail', () => {
    expect(reasonText(t, { reason: 'invalid' })).toBe('text:admin.reason.invalid');
    expect(reasonText(t, { reason: 'invalid', detail: '  ' })).toBe('text:admin.reason.invalid');
    expect(reasonText(t, 'invalid')).toBe('text:admin.reason.invalid');
  });

  it('never shows the detail for other reasons', () => {
    for (const reason of [
      'forbidden',
      'not_found',
      'unauthenticated',
      'conflict',
      'rate_limited',
    ]) {
      expect(reasonText(t, { reason, detail: 'server 42 belongs to someone else' })).not.toContain(
        'server 42',
      );
    }
    expect(reasonText(t, { reason: 'forbidden', detail: 'x' })).toBe('text:admin.reason.forbidden');
    expect(reasonText(t, undefined)).toBe('text:admin.reason.other');
  });
});
