// Copyright The gellee Authors
// SPDX-License-Identifier: Apache-2.0
//
// opencode plugin: adds the project's gellee status to the system prompt
// of every request, as gellee-session-start --text prints it. The script
// runs once per opencode session, in the session's project directory.
// Errors leave the request unchanged: a throw from the hook would fail it.

import { execFile } from "node:child_process";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

interface ContextEvent {
  sessionID: string;
  system: unknown[];
}

interface Ctx {
  location: { directory: string };
  session: {
    hook(name: "context", fn: (event: ContextEvent) => Promise<void>): void;
  };
}

const here =
  (import.meta as { dir?: string }).dir ?? dirname(fileURLToPath(import.meta.url));

// run returns the script's output, or "" when it fails in any way.
function run(script: string, directory: string, timeout: number): Promise<string> {
  return new Promise((resolve) => {
    try {
      execFile(
        script,
        ["--text", "--dir", directory],
        { cwd: directory, timeout },
        (err, stdout) => resolve(err ? "" : String(stdout)),
      );
    } catch {
      resolve("");
    }
  });
}

function setup(ctx: Ctx): void {
  const directory = ctx.location.directory;
  const script =
    process.env.GELLEE_SESSION_START ?? join(here, "..", "bin", "gellee-session-start");
  const timeout = Number(process.env.GELLEE_SESSION_TIMEOUT_MS) || 30_000;
  const texts = new Map<string, Promise<string>>();

  ctx.session.hook("context", async (event) => {
    try {
      let text = texts.get(event.sessionID);
      if (text === undefined) {
        text = run(script, directory, timeout);
        texts.set(event.sessionID, text);
      }
      const value = await text;
      if (value !== "") {
        event.system.push({ type: "text", text: value });
      }
    } catch {
      // The request goes on without the status.
    }
  });
}

export default { id: "gellee-status", setup };
