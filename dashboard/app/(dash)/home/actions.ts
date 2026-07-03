"use server";

import { revalidatePath } from "next/cache";
import { coreFetch } from "@/lib/api";
import type { Panel } from "@/lib/types";

export async function createPanel(
  _prev: { error?: string },
  formData: FormData,
): Promise<{ error?: string }> {
  const title = String(formData.get("title") ?? "").trim();
  const kind = String(formData.get("kind") ?? "");
  const project = String(formData.get("project") ?? "").trim();
  if (!title || !kind) return { error: "Title and kind are required." };

  const params = project ? { project } : {};
  try {
    await coreFetch<Panel>("/admin/api/panels", {
      method: "POST",
      body: JSON.stringify({ title, kind, params, position: 0 }),
    });
    revalidatePath("/home");
    return {};
  } catch {
    return { error: "Failed to create panel." };
  }
}

export async function deletePanel(formData: FormData) {
  const id = String(formData.get("id") ?? "");
  if (!id) return;
  await coreFetch(`/admin/api/panels/${encodeURIComponent(id)}`, { method: "DELETE" });
  revalidatePath("/home");
}
