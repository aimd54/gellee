// Copyright The gellee Authors
// SPDX-License-Identifier: Apache-2.0

import { test } from "node:test";
import assert from "node:assert/strict";
import { chmodSync, mkdtempSync, readFileSync, realpathSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

import plugin from "./gellee-status.ts";

type Hook = (event: { sessionID: string; system: unknown[] }) => Promise<void>;

// fakeScript writes an executable shell script and points the plugin at
// it. The script appends its directory and arguments to a log file.
function fakeScript(body: string): { dir: string; log: string } {
  const dir = realpathSync(mkdtempSync(join(tmpdir(), "gellee-status-")));
  const log = join(dir, "calls.log");
  const script = join(dir, "session-start");
  writeFileSync(
    script,
    `#!/bin/sh\nprintf '%s %s\\n' "$PWD" "$*" >>'${log}'\n${body}\n`,
  );
  chmodSync(script, 0o755);
  process.env.GELLEE_SESSION_START = script;
  return { dir, log };
}

function calls(log: string): string[] {
  try {
    return readFileSync(log, "utf8").trim().split("\n").filter(Boolean);
  } catch {
    return [];
  }
}

// load runs the plugin's setup with a fake context and returns its hook.
async function load(directory: string): Promise<Hook> {
  const hooks: Record<string, Hook> = {};
  const ctx = {
    location: { directory },
    session: {
      hook(name: string, fn: Hook) {
        hooks[name] = fn;
      },
    },
  };
  await plugin.setup(ctx);
  assert.equal(plugin.id, "gellee-status");
  assert.ok(hooks.context, "no context hook registered");
  return hooks.context;
}

test("pushes the script's text onto the system parts", async () => {
  const { dir } = fakeScript("printf 'gellee status for a/b\\n'");
  const hook = await load(dir);
  const event = { sessionID: "s1", system: [] as unknown[] };
  await hook(event);
  assert.deepEqual(event.system, [{ type: "text", text: "gellee status for a/b\n" }]);
});

test("runs once per session, in the session's directory", async () => {
  const { dir, log } = fakeScript("echo text");
  const hook = await load(dir);
  await hook({ sessionID: "s1", system: [] });
  await hook({ sessionID: "s1", system: [] });
  const event = { sessionID: "s1", system: [] as unknown[] };
  await hook(event);
  assert.equal(event.system.length, 1);
  assert.deepEqual(calls(log), [`${dir} --text --dir ${dir}`]);
  await hook({ sessionID: "s2", system: [] });
  assert.equal(calls(log).length, 2);
});

for (const [name, body] of [
  ["exits non-zero", "echo partial; exit 1"],
  ["prints nothing", "true"],
]) {
  test(`leaves the request unchanged when the script ${name}`, async () => {
    const { dir } = fakeScript(body);
    const hook = await load(dir);
    const event = { sessionID: "s1", system: ["kept"] as unknown[] };
    await hook(event);
    assert.deepEqual(event.system, ["kept"]);
  });
}

test("leaves the request unchanged when the script is missing", async () => {
  const { dir } = fakeScript("true");
  process.env.GELLEE_SESSION_START = join(dir, "absent");
  const hook = await load(dir);
  const event = { sessionID: "s1", system: ["kept"] as unknown[] };
  await hook(event);
  assert.deepEqual(event.system, ["kept"]);
});

test("leaves the request unchanged when the script outlasts the limit", async () => {
  const { dir } = fakeScript("sleep 5; echo late");
  process.env.GELLEE_SESSION_TIMEOUT_MS = "200";
  try {
    const hook = await load(dir);
    const event = { sessionID: "s1", system: ["kept"] as unknown[] };
    const started = Date.now();
    await hook(event);
    assert.ok(Date.now() - started < 3000, "the hook waited past the limit");
    assert.deepEqual(event.system, ["kept"]);
  } finally {
    delete process.env.GELLEE_SESSION_TIMEOUT_MS;
  }
});
