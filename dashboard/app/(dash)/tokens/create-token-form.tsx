"use client";

import { useActionState } from "react";
import { createToken } from "./actions";
import type { Team } from "@/lib/types";

export default function CreateTokenForm({ teams }: { teams: Team[] }) {
  const [state, formAction, pending] = useActionState(createToken, {});

  return (
    <div>
      <form action={formAction} className="formrow">
        <select name="team" defaultValue="">
          <option value="">org-wide (no team)</option>
          {teams.map((t) => <option key={t.id} value={t.name}>{t.name}</option>)}
        </select>
        <select name="role" defaultValue="write">
          <option value="read">read</option>
          <option value="write">write</option>
          <option value="admin">admin</option>
        </select>
        <input name="label" placeholder="label (optional)" />
        <button type="submit" disabled={pending}>{pending ? "Creating…" : "Create token"}</button>
      </form>
      {state.error && <p className="error">{state.error}</p>}
      {state.token && (
        <div className="token-reveal mono">
          <strong>Shown once — copy it now:</strong><br />
          {state.token}
        </div>
      )}
    </div>
  );
}
