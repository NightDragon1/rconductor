// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { useMutation } from '@tanstack/react-query';
import { EllipsisVertical } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { api, ApiError, must } from '@/api/client';
import type { Server } from '@/api/servers';
import { Button } from '@/components/ui/button';
import {
  Dialog,
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogTitle,
} from '@/components/ui/dialog';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import { usePhone } from '@/lib/phone';
import { actionMode, actionState, isAdmin } from '@/lib/serverpage';
import { cn } from '@/lib/utils';
import { useNote } from '@/lib/message';

type Action = 'start' | 'stop' | 'restart';
const known = [
  'agent_unavailable',
  'agent_unsupported',
  'action_failed',
  'rate_limited',
  'timeout',
  'server_unavailable',
  'forbidden',
];

// ServerActions are the buttons in the head of the server page: start,
// restart and stop with an agent, the restart over the stop command
// without one (AGT-008, AGT-009, revision 2.4 candidate 16). Moderator and
// supporter get none; the backend checks every action anyway. Stop and
// restart are destructive and ask first (Design 6.1). On a phone they sit
// in a menu in the head (Design 6.6).
export function ServerActions({ server, role }: { server: Server; role?: string }) {
  const { t } = useTranslation();
  const phone = usePhone();
  const mode = actionMode(server, role);
  const state = actionState(server, mode);
  const [confirm, setConfirm] = useState<Action | null>(null);
  const [message, setMessage] = useNote();
  const act = useMutation({
    mutationFn: async (action: Action) =>
      must(
        await api.POST('/servers/{id}/actions', {
          params: { path: { id: server.id } },
          body: { action },
        }),
      ),
    onSuccess: (r) =>
      setMessage({
        ok: true,
        text: (t) => t(r.via === 'rcon' ? 'actions.done.rcon' : `actions.done.${r.action}`),
      }),
    onError: (e) => {
      const reason = e instanceof ApiError ? (e.problem?.reason ?? '') : '';
      setMessage({
        ok: false,
        text: (t) => t(known.includes(reason) ? `actions.error.${reason}` : 'actions.error.other'),
      });
    },
  });
  if (mode === 'none') {
    // An admin learns why the actions are missing (AGT-013).
    return isAdmin(role) && server.agent_id ? (
      <p className="text-body text-muted">{t('actions.unsupported')}</p>
    ) : null;
  }

  const run = (a: Action) => {
    setConfirm(null);
    setMessage(null);
    act.mutate(a);
  };
  const busy = act.isPending;
  const dialogKey =
    mode === 'rcon' ? 'rcon' : confirm === 'stop' ? 'stop' : confirm === 'restart' ? 'restart' : '';

  const confirmDialog = (
    <Dialog open={confirm !== null} onOpenChange={(open) => !open && setConfirm(null)}>
      <DialogContent>
        <DialogTitle>
          {dialogKey && t(`actions.confirm.${dialogKey}Title`, { name: server.name })}
        </DialogTitle>
        <DialogDescription>{dialogKey && t(`actions.confirm.${dialogKey}`)}</DialogDescription>
        <div className="flex justify-end gap-2">
          <DialogClose asChild>
            <Button variant="quiet">{t('actions.cancel')}</Button>
          </DialogClose>
          <Button
            variant={confirm === 'stop' ? 'danger' : 'primary'}
            onClick={() => confirm && run(confirm)}
          >
            {mode === 'rcon'
              ? t('actions.restartRcon')
              : confirm === 'stop'
                ? t('actions.stop')
                : t('actions.restart')}
          </Button>
        </div>
      </DialogContent>
    </Dialog>
  );

  if (phone) {
    return (
      <>
        {/* Not modal: the confirmation opens from the menu. */}
        <DropdownMenu modal={false}>
          <DropdownMenuTrigger asChild>
            <Button
              variant="secondary"
              size="icon"
              className="shrink-0"
              aria-label={t('actions.label')}
            >
              <EllipsisVertical aria-hidden />
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent>
            {mode === 'agent' ? (
              <>
                <DropdownMenuItem disabled={!state.start || busy} onSelect={() => run('start')}>
                  {t('actions.start')}
                </DropdownMenuItem>
                <DropdownMenuItem
                  disabled={!state.restart || busy}
                  onSelect={() => setConfirm('restart')}
                >
                  {t('actions.restart')}
                </DropdownMenuItem>
                <DropdownMenuItem
                  className="text-danger"
                  disabled={!state.stop || busy}
                  onSelect={() => setConfirm('stop')}
                >
                  {t('actions.stop')}
                </DropdownMenuItem>
              </>
            ) : (
              <DropdownMenuItem
                disabled={!state.restart || busy}
                onSelect={() => setConfirm('restart')}
              >
                {t('actions.restartRcon')}
              </DropdownMenuItem>
            )}
          </DropdownMenuContent>
        </DropdownMenu>
        {state.agentGone && <p className="w-full text-body text-muted">{t('actions.agentGone')}</p>}
        <p
          role="status"
          className={cn(
            'w-full empty:hidden',
            message?.ok ? 'text-body text-ok' : 'text-body text-danger',
          )}
        >
          {message?.text}
        </p>
        {confirmDialog}
      </>
    );
  }

  return (
    <div className="flex flex-col items-end gap-2">
      <div role="group" aria-label={t('actions.label')} className="flex flex-wrap gap-2">
        {mode === 'agent' ? (
          <>
            <Button
              variant="secondary"
              disabled={!state.start || busy}
              onClick={() => run('start')}
            >
              {t('actions.start')}
            </Button>
            <Button
              variant="secondary"
              disabled={!state.restart || busy}
              onClick={() => setConfirm('restart')}
            >
              {t('actions.restart')}
            </Button>
            <Button
              variant="secondary"
              className="border-danger text-danger"
              disabled={!state.stop || busy}
              onClick={() => setConfirm('stop')}
            >
              {t('actions.stop')}
            </Button>
          </>
        ) : (
          <Button
            variant="secondary"
            disabled={!state.restart || busy}
            onClick={() => setConfirm('restart')}
          >
            {t('actions.restartRcon')}
          </Button>
        )}
      </div>
      {state.agentGone && <p className="text-body text-muted">{t('actions.agentGone')}</p>}
      <p role="status" className={message?.ok ? 'text-body text-ok' : 'text-body text-danger'}>
        {message?.text}
      </p>
      {confirmDialog}
    </div>
  );
}
