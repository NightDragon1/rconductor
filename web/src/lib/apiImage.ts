// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { useEffect, useState } from 'react';
import { apiBase, requestHeader } from '@/api/client';

// useApiImage loads a picture of the API with the request header of the
// panel (SEC-014, D-138), which an <img src> cannot send, and returns an
// object URL for it; undefined while loading, on an error or without path.
export function useApiImage(path: string | null): string | undefined {
  const [loaded, setLoaded] = useState<{ path: string; url: string }>();
  useEffect(() => {
    if (!path) return;
    let alive = true;
    let made: string | undefined;
    void fetch(`${apiBase()}${path}`, { credentials: 'same-origin', headers: requestHeader })
      .then((r) => (r.ok ? r.blob() : null))
      .then((b) => {
        if (!alive || !b) return;
        made = URL.createObjectURL(b);
        setLoaded({ path, url: made });
      })
      .catch(() => undefined);
    return () => {
      alive = false;
      if (made) URL.revokeObjectURL(made);
    };
  }, [path]);
  return path && loaded?.path === path ? loaded.url : undefined;
}
