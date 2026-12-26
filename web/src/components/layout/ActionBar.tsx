// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { Button } from '@/components/ui/button';

// ActionBar is the row of actions below a form or a section (FB-14), the
// actions on the right. With changes it is the bar of unsaved changes:
// "<n> unsaved changes" with Discard and Save changes, both off while
// nothing has changed or busy; children come before the two buttons.
export function ActionBar({
  changes,
  onDiscard,
  onSave,
  busy = false,
  children,
}: {
  changes?: number;
  onDiscard?: () => void;
  onSave?: () => void;
  busy?: boolean;
  children?: ReactNode;
}) {
  const { t } = useTranslation();
  const unsaved = changes !== undefined;
  const none = !changes || busy;
  return (
    <div className="flex flex-wrap items-center justify-end gap-2 border-t border-border pt-stack">
      {unsaved && (
        <span role="status" className="mr-auto text-body text-muted">
          {changes > 0 ? t('layout.unsaved', { count: changes }) : ''}
        </span>
      )}
      {children}
      {unsaved && (
        <>
          <Button type="button" variant="secondary" disabled={none} onClick={onDiscard}>
            {t('layout.discard')}
          </Button>
          <Button type="button" disabled={none} onClick={onSave}>
            {t('layout.save')}
          </Button>
        </>
      )}
    </div>
  );
}
