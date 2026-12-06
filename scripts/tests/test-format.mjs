import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { mkdtempSync, mkdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import test from "node:test";

const root = resolve(dirname(fileURLToPath(import.meta.url)), "../..");
const formatterBin = process.env.FORMATTER_BIN;

test("format and fmt agree in regular checkouts and linked worktrees", () => {
  assert.ok(formatterBin, "run this test with make test-format");
  mkdirSync(join(root, ".cache"), { recursive: true });
  const temp = mkdtempSync(join(root, ".cache/format-test-"));
  const tags = '`json:"short" yaml:"short"`';
  const original = `package example\n\ntype record struct {\n A string ${tags}\n B string \`json:"much_longer" yaml:"long"\`\n}\n\n` +
    `func example( ) { println( ${Array(15).fill('"example argument"').join(", ")} ) }\n`;
  const normalized = spawnSync(join(formatterBin, "gofumpt"), [], { input: original, encoding: "utf8" });
  assert.equal(normalized.status, 0, normalized.stderr);
  const env = { ...process.env, GIT_CONFIG_NOSYSTEM: "1", GIT_CONFIG_GLOBAL: "/dev/null" };
  function run(cwd, command, args, expected = 0) {
    const result = spawnSync(command, args, { cwd, env, encoding: "utf8" });
    assert.equal(result.status, expected, `${command} ${args.join(" ")}\n${result.stdout}\n${result.stderr}`);
    return result;
  }
  try {
    const checkout = join(temp, "checkout");
    const worktree = join(temp, "worktree");
    mkdirSync(checkout);
    run(checkout, "git", ["init", "-q"]);
    writeFileSync(join(checkout, "sample file.go"), original);
    run(checkout, "git", ["add", "sample file.go"]);
    run(checkout, "git", ["-c", "user.name=Formatter Test", "-c", "user.email=formatter@example.invalid",
      "-c", "commit.gpgsign=false", "commit", "-qm", "Add formatting fixture"]);
    run(checkout, "git", ["worktree", "add", "--detach", worktree, "HEAD"]);

    const shadow = join(temp, "shadow");
    mkdirSync(shadow);
    for (const name of ["gofumpt", "golines"]) {
      writeFileSync(join(shadow, name), "#!/bin/sh\necho unexpected formatter from PATH >&2\nexit 99\n", { mode: 0o755 });
    }
    env.PATH = `${shadow}:${env.PATH}`;
    const outputs = [];
    for (const cwd of [worktree, checkout]) {
      writeFileSync(join(cwd, "untracked.go"), normalized.stdout);
      const makeArgs = ["-f", join(root, "Makefile"), `FORMATTER_BIN=${formatterBin}`];
      run(cwd, "make", [...makeArgs, "format"]);
      const formatted = readFileSync(join(cwd, "sample file.go"), "utf8");
      assert.notEqual(formatted, original, "format must reach tracked Go files");
      assert.ok(formatted.split("\n").every(line => line.length <= 120));
      assert.ok(formatted.includes(tags), "format must preserve spacing inside struct tags");
      assert.equal(readFileSync(join(cwd, "untracked.go"), "utf8"), normalized.stdout);
      run(cwd, "git", ["diff", "--exit-code"], 1);
      run(cwd, "git", ["add", "sample file.go"]);
      run(cwd, "make", [...makeArgs, "fmt"]);
      run(cwd, "git", ["diff", "--exit-code"]);
      outputs.push(formatted);
    }
    assert.equal(outputs[0], outputs[1]);
  } finally {
    rmSync(temp, { recursive: true, force: true });
  }
});
