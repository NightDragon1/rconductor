// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import type { QueryClient } from '@tanstack/react-query';
import { api, type Session } from '@/api/client';
import { meKey } from '@/api/me';
import { sessionKey } from '@/api/session';
import { browserLanguage, switchLanguage } from '@/i18n';

// followSession keeps the interface in the language of the signed-in user
// (NFR-007): a user without one gets that of the browser, stored once
// (D-317, D-335); without a session the browser decides (D-340).
export function followSession(qc: QueryClient) {
  let asked = '';
  const follow = (session: Session | null | undefined) => {
    const language = session?.user.language;
    if (language || !session) return void switchLanguage(language ?? browserLanguage());
    // Until then the panel refuses the change (AUTH-008, AUTH-010).
    if (session.must_change_password || session.totp_setup_required) return;
    if (asked === session.user.id) return;
    asked = session.user.id;
    void store(qc, browserLanguage());
  };
  return qc.getQueryCache().subscribe((e) => {
    if (e.query.queryHash !== JSON.stringify(sessionKey)) return;
    if (e.type === 'removed') follow(null);
    else if (e.type === 'updated' && e.action.type === 'success')
      follow(e.query.state.data as Session | null);
  });
}

async function store(qc: QueryClient, language: string) {
  const r = await api.PATCH('/me', { body: { language } });
  if (!r.response.ok) return;
  qc.setQueryData<Session | null>(
    sessionKey,
    (s) => s && { ...s, user: { ...s.user, language: s.user.language ?? language } },
  );
  await qc.invalidateQueries({ queryKey: meKey, exact: true });
}
