"use client";

import { useActionState } from "react";
import { createPanel } from "./actions";

export default function PanelsForm() {
  const [state, formAction, pending] = useActionState(createPanel, {});

  return (
    <form action={formAction} className="formrow">
      <input name="title" placeholder="Panel title" required />
      <select name="kind" defaultValue="counter">
        <option value="counter">counter</option>
        <option value="top_projects">top_projects</option>
        <option value="timeseries">timeseries</option>
      </select>
      <input name="project" placeholder="project (for timeseries, optional)" />
      <button type="submit" disabled={pending}>{pending ? "Adding…" : "Add panel"}</button>
      {state.error && <p className="error">{state.error}</p>}
    </form>
  );
}
