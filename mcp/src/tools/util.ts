import type { Config } from "../config.js";
import { readHead } from "../git.js";

// resolveProject picks the project name: explicit arg > configured default >
// the current repo's name (from git). Returns "" if none can be determined.
export function resolveProject(arg: string | undefined, cfg: Config): string {
  if (arg) return arg;
  if (cfg.project) return cfg.project;
  try {
    return readHead().repo;
  } catch {
    return "";
  }
}
