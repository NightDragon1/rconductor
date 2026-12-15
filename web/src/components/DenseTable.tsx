// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

// The dense layout moves into the DataTable (FB-14); this module goes once
// every page uses it.
export { rowButton } from '@/components/layout/DataTable';
export { useWide, wideQuery } from '@/lib/wide';

// Cells of an administration table: as today below lg, rows of about
// 30 px from lg on.
export const cell = 'p-3 lg:px-3 lg:py-1';
export const headCell = `${cell} font-medium`;
