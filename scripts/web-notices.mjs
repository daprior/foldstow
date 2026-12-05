// Prints license notices for the npm packages in the web UI's production
// dependency tree (what can end up in the bundle). Used by third-party-notices.sh.
import { execFileSync } from "node:child_process";
import { readdirSync, readFileSync } from "node:fs";
import { join, dirname } from "node:path";
import { fileURLToPath } from "node:url";

const web = join(dirname(fileURLToPath(import.meta.url)), "..", "web");
const out = execFileSync("pnpm", ["--dir", web, "licenses", "list", "--prod", "--json"], { encoding: "utf8", maxBuffer: 64 << 20 });
const byLicense = JSON.parse(out);
const pkgs = [];
for (const [license, list] of Object.entries(byLicense)) {
  for (const p of list) {
    for (const [i, version] of (p.versions ?? [p.version]).entries()) {
      pkgs.push({ name: p.name, version, license, dir: (p.paths ?? [p.path])[i] });
    }
  }
}
pkgs.sort((a, b) => a.name.localeCompare(b.name) || String(a.version).localeCompare(String(b.version)));
for (const p of pkgs) {
  const files = p.dir ? readdirSync(p.dir).filter((f) => /^(licen[cs]e|copying|notice)/i.test(f)) : [];
  console.log("=".repeat(80));
  console.log(`${p.name}@${p.version} (${p.license})`);
  console.log("=".repeat(80));
  if (files.length === 0) console.log(`License: ${p.license} (no license file in the package)`);
  for (const f of files) {
    console.log(`--- ${f}`);
    console.log(readFileSync(join(p.dir, f), "utf8"));
  }
  console.log();
}
