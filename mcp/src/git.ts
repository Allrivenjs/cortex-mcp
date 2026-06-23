// git.ts — runs git locally in the agent's working directory. This is the work
// the Go Core cannot do: it lives on the agent's machine, in the right cwd.
import { execFileSync } from "node:child_process";
import { basename } from "node:path";

export interface GitInfo {
  sha: string;
  branch: string;
  author: string;
  committedAt: string; // ISO 8601
  filesChanged: string[];
  diffStat: string; // "+N -M"
  repo: string;
  remoteUrl: string;
}

function git(args: string[], cwd: string): string {
  return execFileSync("git", args, { cwd, encoding: "utf8" }).trim();
}

function safe(fn: () => string): string {
  try {
    return fn();
  } catch {
    return "";
  }
}

// readHead collects the mechanical metadata of the current HEAD commit.
export function readHead(cwd: string = process.cwd()): GitInfo {
  const sha = git(["rev-parse", "HEAD"], cwd);
  const branch = safe(() => git(["rev-parse", "--abbrev-ref", "HEAD"], cwd));
  const author = safe(() => git(["log", "-1", "--format=%an", "HEAD"], cwd));
  const committedAt = safe(() => git(["log", "-1", "--format=%aI", "HEAD"], cwd));

  // numstat: "<added>\t<deleted>\t<file>" per file; "-" means binary.
  // `git show` handles the root (parentless) commit, unlike diff-tree without
  // --root, so derive both the file list and the +/- counts from it.
  let adds = 0;
  let dels = 0;
  const filesChanged: string[] = [];
  const numstat = safe(() =>
    git(["show", "--numstat", "--format=", "HEAD"], cwd),
  );
  for (const line of numstat.split("\n")) {
    if (!line.trim()) continue;
    const [a, d, file] = line.split("\t");
    if (a && a !== "-") adds += Number(a) || 0;
    if (d && d !== "-") dels += Number(d) || 0;
    if (file) filesChanged.push(file);
  }

  const toplevel = safe(() => git(["rev-parse", "--show-toplevel"], cwd));
  const repo = toplevel ? basename(toplevel) : basename(cwd);
  const remoteUrl = safe(() => git(["config", "--get", "remote.origin.url"], cwd));

  return {
    sha,
    branch,
    author,
    committedAt,
    filesChanged,
    diffStat: `+${adds} -${dels}`,
    repo,
    remoteUrl,
  };
}
