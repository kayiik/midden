// Local, bounded adapter to the installed Mermaid CLI package's public API.
import fs from "node:fs/promises";
import path from "node:path";
import { createRequire } from "node:module";
import { pathToFileURL } from "node:url";

const options = {};
for (let i = 2; i < process.argv.length; i++) {
  const name = process.argv[i];
  if (name === "--fixture-browser") { options.fixture = true; continue; }
  if (!["--input", "--out", "--mermaid-cli", "--browser", "--config"].includes(name) || !process.argv[i + 1]) throw new Error("Use --input FILE.mmd --out NEW.svg|png --mermaid-cli CLI_JS --browser BROWSER --config CONFIG_JSON");
  options[name.slice(2)] = process.argv[++i];
}
for (const name of ["input", "out", "mermaid-cli", "browser", "config"]) if (!options[name]) throw new Error(`Missing --${name}`);
const output = path.resolve(options.out), format = path.extname(output).slice(1).toLowerCase();
if (!["svg", "png"].includes(format)) throw new Error("Diagram output must end in .svg or .png");
try { await fs.lstat(output); throw new Error("Diagram output already exists"); } catch (error) { if (error.code !== "ENOENT") throw error; }
const input = await fs.readFile(options.input);
if (!input.length || input.length > 32000) throw new Error("Diagram source must contain 1..32000 bytes");
const config = JSON.parse(await fs.readFile(options.config, "utf8"));
if (config.securityLevel !== "strict" || config.htmlLabels !== false) throw new Error("Use the supplied strict, non-HTML Mermaid configuration");
const require = createRequire(path.resolve(options["mermaid-cli"]));
async function loadRenderer() {
  const name = "@mermaid-js/mermaid-cli";
  try {
    return import(pathToFileURL(require.resolve(name)).href);
  } catch (error) {
    if (error.code !== "ERR_PACKAGE_PATH_NOT_EXPORTED") throw error;
    // Mermaid CLI 11 exposes only the import condition. Use its own resolver
    // relative to the selected CLI, not an unrelated package in the workspace.
    const { resolve } = await import(pathToFileURL(require.resolve("import-meta-resolve")).href);
    return import(resolve(name, pathToFileURL(options["mermaid-cli"]).href));
  }
}
const [{ default: puppeteer }, { renderMermaid }] = await Promise.all([
  import(pathToFileURL(require.resolve("puppeteer")).href),
  loadRenderer(),
]);
let browser, deadline;
const watchdog = setTimeout(() => { console.error("Diagram rendering exceeded 100 seconds"); process.exit(1); }, 100000);
try {
  for (let attempt = 0; attempt < 2; attempt++) {
    try {
      browser = await puppeteer.launch({ executablePath: options.browser, headless: true, pipe: true, timeout: 20000, protocolTimeout: 30000,
        args: options.fixture ? ["--no-sandbox", "--disable-gpu"] : [] });
      break;
    } catch (error) {
      if (attempt || !String(error.message).includes("Target.setDiscoverTargets")) throw error;
      console.error("Retrying one timed-out browser discovery; no output has been written.");
    }
  }
  const result = await Promise.race([
    renderMermaid(browser, input.toString("utf8"), format, { mermaidConfig: config, fontEmbed: false }),
    new Promise((_, reject) => { deadline = setTimeout(() => reject(new Error("Diagram rendering exceeded 40 seconds")), 40000); }),
  ]);
  if (!result.data?.length || result.data.length > 16 * 1048576) throw new Error("Rendered diagram must be nonempty and at most 16 MiB");
  const file = await fs.open(output, "wx", 0o600);
  try { await file.writeFile(result.data); } finally { await file.close(); }
  console.log(JSON.stringify({ path: options.out, format, renderer: "installed Mermaid CLI public renderMermaid API", provenance: "generated diagram, not recorded evidence" }));
} finally {
  clearTimeout(deadline); await browser?.close(); clearTimeout(watchdog);
}
