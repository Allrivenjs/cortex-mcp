"use server";

import { revalidatePath } from "next/cache";
import { coreFetch } from "@/lib/api";
import type { LeakRule } from "@/lib/types";

export async function setAlertStatus(formData: FormData) {
  const id = String(formData.get("id") ?? "");
  const status = String(formData.get("status") ?? "");
  if (!id || !status) return;
  await coreFetch(`/admin/api/leaks/${encodeURIComponent(id)}/status`, {
    method: "POST",
    body: JSON.stringify({ status }),
  });
  revalidatePath("/leaks");
}

export async function toggleRule(formData: FormData) {
  const id = String(formData.get("id") ?? "");
  const enabled = formData.get("enabled") === "true";
  if (!id) return;
  await coreFetch(`/admin/api/leak-rules/${encodeURIComponent(id)}/toggle`, {
    method: "POST",
    body: JSON.stringify({ enabled }),
  });
  revalidatePath("/leaks");
}

export async function deleteRule(formData: FormData) {
  const id = String(formData.get("id") ?? "");
  if (!id) return;
  await coreFetch(`/admin/api/leak-rules/${encodeURIComponent(id)}`, { method: "DELETE" });
  revalidatePath("/leaks");
}

export async function createRule(
  _prev: { error?: string },
  formData: FormData,
): Promise<{ error?: string }> {
  const name = String(formData.get("name") ?? "").trim();
  const pattern = String(formData.get("pattern") ?? "").trim();
  const severity = String(formData.get("severity") ?? "medium");
  if (!name || !pattern) return { error: "Name and pattern are required." };
  try {
    await coreFetch<LeakRule>("/admin/api/leak-rules", {
      method: "POST",
      body: JSON.stringify({ name, pattern, severity }),
    });
    revalidatePath("/leaks");
    return {};
  } catch (e) {
    return { error: e instanceof Error ? e.message : "Failed to create rule." };
  }
}
