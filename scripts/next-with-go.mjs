import { spawn, spawnSync } from "node:child_process";
import { randomBytes } from "node:crypto";
import { once } from "node:events";
import { mkdtempSync, rmSync } from "node:fs";
import { createRequire } from "node:module";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { createInterface } from "node:readline";

const [command, ...args] = process.argv.slice(2);
const require = createRequire(import.meta.url);
const nextRequire = createRequire(require.resolve("next/package.json"));
const next = join(dirname(require.resolve("next/package.json")), "dist", "bin", "next");
const { loadEnvConfig } = nextRequire("@next/env");
loadEnvConfig(process.cwd(), command === "dev");

const children = [];
const shutdown = (signal) => {
  for (const { process: child } of children) child.kill(signal);
};
process.once("SIGINT", () => shutdown("SIGINT"));
process.once("SIGTERM", () => shutdown("SIGTERM"));

function start(file, childArgs, options) {
  const child = spawn(file, childArgs, options);
  const done = once(child, "exit").then(([code]) => code ?? 1);
  const running = { process: child, done };
  children.push(running);
  return running;
}

let workingDirectory;
try {
  let backend;
  const env = { ...process.env };
  if (!env.ARGUS_GO_URL) {
    workingDirectory = mkdtempSync(join(tmpdir(), "argus-go-"));
    const executable = join(workingDirectory, process.platform === "win32" ? "argus.exe" : "argus");
    const build = spawnSync("go", ["-C", "backend", "build", "-o", executable, "."], { stdio: "inherit" });
    if (build.error) throw build.error;
    if (build.status !== 0) throw new Error("Go 后端构建失败");

    env.ARGUS_GO_TOKEN = randomBytes(32).toString("hex");
    backend = start(executable, [], {
      env: { ...env, ARGUS_GO_ADDR: "127.0.0.1:0" },
      stdio: ["ignore", "pipe", "inherit"],
    });
    const stdout = createInterface({ input: backend.process.stdout });
    const [address] = await Promise.race([
      once(stdout, "line"),
      backend.done.then(() => {
        throw new Error("Go 后端启动失败");
      }),
    ]);
    stdout.close();
    env.ARGUS_GO_URL = "http://" + address;
  }

  const app = start(process.execPath, [next, command, ...args], { env, stdio: "inherit" });
  process.exitCode = backend ? await Promise.race([app.done, backend.done.then(() => 1)]) : await app.done;
} catch (error) {
  console.error(error instanceof Error ? error.message : error);
  process.exitCode = 1;
} finally {
  shutdown("SIGTERM");
  await Promise.allSettled(children.map(({ done }) => done));
  if (workingDirectory) rmSync(workingDirectory, { recursive: true, force: true });
}
