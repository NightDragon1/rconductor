// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import type { Preview, PreviewEffect, ZoneDecision } from '@/api/zones';
import { ActionBar } from '@/components/layout/ActionBar';
import { Section } from '@/components/layout/Section';
import { Button } from '@/components/ui/button';
import { Dialog, DialogContent, DialogDescription, DialogTitle } from '@/components/ui/dialog';
import { effectText } from '@/lib/problem';

type Choice = ZoneDecision['choice'];

// PreviewDialog shows what a change of the server admins does, zone by
// zone, and asks the decisions M-3 (zone changed in part) and M-6 (last
// admin gone), each with its default chosen (D-133). Nothing is stored
// before "Save changes"; Back leaves everything as it was (M-4). A choice
// asks for the preview again (onChoose), as its effects differ.
export function PreviewDialog({
  preview,
  zoneName,
  busy,
  error,
  onBack,
  onChoose,
  onSave,
}: {
  preview: Preview;
  zoneName: (id: string) => string;
  busy: boolean;
  error: string;
  onBack: () => void;
  onChoose: (decisions: ZoneDecision[]) => void;
  onSave: (decisions: ZoneDecision[]) => void;
}) {
  const { t } = useTranslation();
  const [choice, setChoice] = useState<Record<string, Choice>>(() =>
    Object.fromEntries(preview.decisions.map((d) => [d.zone_id, d.default as Choice])),
  );
  // One section per zone, in the order the panel named them; effects
  // without a zone go into a section of their own.
  const zones: string[] = [];
  for (const z of [
    ...preview.effects.map((e) => e.zone_id ?? ''),
    ...preview.decisions.map((d) => d.zone_id),
  ]) {
    if (!zones.includes(z)) zones.push(z);
  }
  const effectsOf = (z: string) => preview.effects.filter((e) => (e.zone_id ?? '') === z);
  const decided = (by: Record<string, Choice>) =>
    preview.decisions.map((d) => ({
      zone_id: d.zone_id,
      choice: by[d.zone_id] ?? (d.default as Choice),
    }));
  const choose = (zone: string, c: Choice) => {
    const next = { ...choice, [zone]: c };
    setChoice(next);
    onChoose(decided(next));
  };

  return (
    <Dialog open onOpenChange={(o) => !o && onBack()}>
      <DialogContent className="max-h-[90vh] max-w-2xl overflow-y-auto">
        <DialogTitle>{t('zones.preview.title')}</DialogTitle>
        <DialogDescription>
          {zones.length === 0 ? t('zones.preview.nothing') : t('zones.preview.explain')}
        </DialogDescription>
        {zones.map((z) => {
          const name = z ? zoneName(z) : t('zones.preview.general');
          const label = z ? t('zones.preview.zone', { name }) : name;
          const d = preview.decisions.find((x) => x.zone_id === z);
          return (
            <Section key={z || 'general'} title={label}>
              <Effects effects={effectsOf(z)} />
              {d && (
                <Decision
                  zone={name}
                  kind={d.kind}
                  options={d.options as Choice[]}
                  value={choice[z] ?? (d.default as Choice)}
                  onChange={(c) => choose(z, c)}
                />
              )}
            </Section>
          );
        })}
        {error && (
          <p role="alert" className="text-body text-danger">
            {error}
          </p>
        )}
        <ActionBar>
          <Button variant="quiet" onClick={onBack}>
            {t('zones.preview.back')}
          </Button>
          <Button disabled={busy} onClick={() => onSave(decided(choice))}>
            {t('zones.save')}
          </Button>
        </ActionBar>
      </DialogContent>
    </Dialog>
  );
}

function Effects({ effects }: { effects: PreviewEffect[] }) {
  const { t } = useTranslation();
  if (effects.length === 0) return null;
  return (
    <ul className="list-disc pl-5 text-body">
      {effects.map((e, i) => (
        <li
          key={i}
          className={
            e.kind === 'access_lost' ? 'text-danger' : e.kind === 'access_gained' ? 'text-ok' : ''
          }
        >
          {effectText(t, e)}
        </li>
      ))}
    </ul>
  );
}

function Decision({
  zone,
  kind,
  options,
  value,
  onChange,
}: {
  zone: string;
  kind: 'partial' | 'last_admin';
  options: Choice[];
  value: Choice;
  onChange: (c: Choice) => void;
}) {
  const { t } = useTranslation();
  const name = useId();
  return (
    <fieldset className="flex flex-col gap-2">
      <legend className="mb-1 text-body text-muted">
        {t(kind === 'partial' ? 'zones.preview.askPartial' : 'zones.preview.askLast', { zone })}
      </legend>
      {options.map((o) => (
        <label
          key={o}
          className="flex min-h-11 items-start gap-2 rounded-md border border-border p-2 text-body has-[:checked]:border-accent"
        >
          <input
            type="radio"
            name={name}
            className="mt-1"
            checked={value === o}
            onChange={() => onChange(o)}
          />
          <span>
            <span className="font-semibold">{t(`zones.choice.${o}`)}</span>
            <span className="block text-muted">{t(`zones.choice.${o}Hint`)}</span>
          </span>
        </label>
      ))}
    </fieldset>
  );
}
