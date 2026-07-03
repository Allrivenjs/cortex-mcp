"use client";

import { useActionState } from "react";
import { applyLicense } from "./license-actions";
import type { LicenseState } from "@/lib/types";

export default function LicenseLock({ state, canApply }: { state: LicenseState; canApply: boolean }) {
  const [formState, formAction, pending] = useActionState(applyLicense, {});

  return (
    <div className="shell" style={{ gridTemplateColumns: "1fr" }}>
      <main className="main">
        <div className="card" style={{ maxWidth: 520, margin: "10vh auto" }}>
          <h1>Instance locked</h1>
          <p className="muted">
            {state.reason ?? "This Cortex instance is locked."} All API and dashboard functionality is
            disabled until a valid license is applied.
          </p>
          {state.org && <p className="muted">Org: {state.org} · Plan: {state.plan}</p>}
          {canApply ? (
            <form action={formAction}>
              <textarea
                name="license"
                placeholder="Paste the signed license JSON here"
                rows={8}
                className="mono"
                style={{ width: "100%", marginTop: 12 }}
                required
              />
              <button type="submit" disabled={pending} style={{ marginTop: 8 }}>
                {pending ? "Applying…" : "Apply license"}
              </button>
              {formState.error && <p className="error">{formState.error}</p>}
            </form>
          ) : (
            <p className="muted">Ask an org admin to apply a new license to unlock this instance.</p>
          )}
        </div>
      </main>
    </div>
  );
}
