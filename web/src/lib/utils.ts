// SPDX-FileCopyrightText: 2023 shadcn
// SPDX-License-Identifier: MIT
// Adapted from shadcn/ui (https://github.com/shadcn-ui/ui), Copyright (c) 2023
// shadcn, MIT License; see THIRD_PARTY_NOTICES.md. Changed: RCONductor tokens and text sizes.
import { clsx, type ClassValue } from 'clsx';
import { extendTailwindMerge } from 'tailwind-merge';

// The text sizes of index.css: without them twMerge takes text-body for a
// colour and drops it beside a text colour.
const twMerge = extendTailwindMerge({
  extend: { theme: { text: ['body', 'hint', 'section-title', 'page-title'] } },
});

export function cn(...inputs: ClassValue[]) {
  return twMerge(clsx(inputs));
}
