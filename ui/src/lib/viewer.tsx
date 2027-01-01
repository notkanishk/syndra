"use client";

import { createContext, useContext, useMemo } from "react";

import type { Audience } from "@/lib/nav";

/** Who is looking: an operator (the console) or a member (their own rail). */
interface Viewer {
  audience: Audience;
  isOperator: boolean;
  /** The signed-in person's id, so a list can say "this is you". */
  selfId?: string;
}

const ViewerContext = createContext<Viewer | null>(null);

export function ViewerProvider({
  isOperator,
  selfId,
  children,
}: {
  isOperator: boolean;
  selfId?: string;
  children: React.ReactNode;
}) {
  const value = useMemo<Viewer>(
    () => ({ audience: isOperator ? "operator" : "member", isOperator, selfId }),
    [isOperator, selfId],
  );
  return <ViewerContext.Provider value={value}>{children}</ViewerContext.Provider>;
}

/** Permissive outside a provider, so a part renders in tests and in the signed-out layout. */
const NO_VIEWER: Viewer = { audience: "operator", isOperator: false };

export function useViewer(): Viewer {
  return useContext(ViewerContext) ?? NO_VIEWER;
}
