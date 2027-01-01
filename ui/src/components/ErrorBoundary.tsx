"use client";

import React from "react";
import { Button } from "@/components/ui/Button";

interface ErrorBoundaryState {
  error: Error | null;
}

/**
 * Page-scoped error boundary. Catches render errors that escape try/catch and
 * renders a recovery surface rather than letting the tree crash and take the
 * shell with it.
 *
 * It says nothing was changed for the same reason the list-level error state
 * does: after a failure on a screen about who can operate a laser cutter, the
 * first question is whether the failure did something.
 */
export class ErrorBoundary extends React.Component<
  {
    children: React.ReactNode;
    /** Drawn in place of the children once they throw; `reset` draws them again. Omitted: the page-wide card. */
    fallback?: (reset: () => void) => React.ReactNode;
  },
  ErrorBoundaryState
> {
  state: ErrorBoundaryState = { error: null };

  static getDerivedStateFromError(error: Error): ErrorBoundaryState {
    return { error };
  }

  componentDidCatch(error: Error, info: React.ErrorInfo) {
    if (typeof console !== "undefined") {
      console.error("[ErrorBoundary]", error, info);
    }
  }

  reset = () => this.setState({ error: null });

  render() {
    if (this.state.error) {
      if (this.props.fallback) return this.props.fallback(this.reset);
      return (
        <div
          role="alert"
          // An error is like a Notice: not answered by light (A-25 moment 2).
          data-no-hand=""
          className="flex flex-col gap-2.5 rounded-card border border-danger-line bg-surface-1 px-6 py-7"
        >
          <div className="type-empty-title">This page couldn&rsquo;t render.</div>
          <p className="measure text-body text-muted">
            Something went wrong while drawing it. Nothing was changed. Try again, or reload if it
            keeps happening.
          </p>
          <Button variant="outline" onClick={this.reset}>
            Try again
          </Button>
        </div>
      );
    }

    return this.props.children;
  }
}
