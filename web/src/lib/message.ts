// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import type { TFunction } from 'i18next';
import { useCallback, useState } from 'react';
import { useTranslation } from 'react-i18next';

// Say is a text that is not finished yet: its key and values, put into
// words on every render. A state holds this and never a finished text, so
// a message on the page follows a change of the language (NFR-007).
export type Say = (t: TFunction) => string;

// useText is a state for a message such as an error; '' without one.
export function useText(): [string, (say?: Say) => void] {
  const { t } = useTranslation();
  const [now, set] = useState<{ say?: Say }>({});
  return [now.say?.(t) ?? '', useCallback((say) => set({ say }), [])];
}

export type Note = { ok: boolean; text: Say };

// useNote is a state for the outcome of an action.
export function useNote(): [{ ok: boolean; text: string } | null, (n: Note | null) => void] {
  const { t } = useTranslation();
  const [now, set] = useState<Note | null>(null);
  return [now && { ok: now.ok, text: now.text(t) }, set];
}
