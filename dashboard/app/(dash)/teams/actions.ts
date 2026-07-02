"use server";

import { revalidatePath } from "next/cache";
import { coreFetch } from "@/lib/api";

export async function createTeam(formData: FormData) {
  const name = String(formData.get("name") ?? "").trim();
  if (!name) return;
  await coreFetch("/admin/api/teams", { method: "POST", body: JSON.stringify({ name }) });
  revalidatePath("/teams");
}

export async function addMember(formData: FormData) {
  const team = String(formData.get("team") ?? "");
  const email = String(formData.get("email") ?? "").trim();
  const role = String(formData.get("role") ?? "member");
  if (!team || !email) return;
  await coreFetch(`/admin/api/teams/${encodeURIComponent(team)}/members`, {
    method: "POST",
    body: JSON.stringify({ email, role }),
  });
  revalidatePath("/teams");
}

export async function grantProject(formData: FormData) {
  const team = String(formData.get("team") ?? "");
  const project = String(formData.get("project") ?? "").trim();
  if (!team || !project) return;
  await coreFetch(`/admin/api/teams/${encodeURIComponent(team)}/grants`, {
    method: "POST",
    body: JSON.stringify({ project }),
  });
  revalidatePath("/teams");
}

export async function revokeGrant(formData: FormData) {
  const team = String(formData.get("team") ?? "");
  const project = String(formData.get("project") ?? "");
  if (!team || !project) return;
  await coreFetch(`/admin/api/teams/${encodeURIComponent(team)}/grants/${encodeURIComponent(project)}`, {
    method: "DELETE",
  });
  revalidatePath("/teams");
}
