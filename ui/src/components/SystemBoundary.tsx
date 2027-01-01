"use client";

import type { ReactNode } from "react";

import { ErrorBoundary } from "@/components/ErrorBoundary";
import { couldntShow, SHOW_AGAIN_NEXT, TRY_AGAIN } from "@/components/results/copy";
import { Notice } from "@/components/ui/Notice";
import { NOTHING_CHANGED } from "@/lib/outcome";

/**
 * One system's part of a page, caught where it stands (addon-contract, "each
 * system fails alone"). A card that throws while drawing becomes one Notice in
 * its own place, naming its system; its neighbours and the page stay. Data
 * failures never get here: `Read<T>` already says those per system.
 *
 * `name` is the system's display name (`view.name`, or `useSystemNames`), never its id.
 */
export function SystemBoundary({ name, children }: { name: string; children: ReactNode }) {
  return (
    <ErrorBoundary
      fallback={(reset) => (
        <Notice
          tone="danger"
          blocking
          title={couldntShow(name)}
          action={{ label: TRY_AGAIN, onClick: reset }}
          next={SHOW_AGAIN_NEXT}
        >
          {NOTHING_CHANGED}
        </Notice>
      )}
    >
      {children}
    </ErrorBoundary>
  );
}
