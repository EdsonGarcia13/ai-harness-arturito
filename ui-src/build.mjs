import { build } from "esbuild";
import { mkdirSync, writeFileSync } from "node:fs";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const outPath = resolve(here, "../cmd/harness/ui/card.html");

const result = await build({
  entryPoints: [resolve(here, "app.ts")],
  bundle: true,
  minify: true,
  format: "esm",
  target: "es2022",
  write: false,
});

const js = result.outputFiles[0].text.replace(/<\/script/gi, "<\\/script");

const html = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8" />
<meta name="viewport" content="width=device-width,initial-scale=1" />
<title>Arturito</title>
<style>
  :root { color-scheme: light dark; }
  * { box-sizing: border-box; }
  body {
    margin: 0;
    padding: 8px;
    background: transparent;
    color: var(--color-text-primary, #e2e8f0);
    font-family: var(--font-sans, system-ui, -apple-system, Segoe UI, sans-serif);
    font-size: 13px;
    line-height: 1.45;
  }
  .card {
    background: var(--color-background-secondary, #0f172a);
    border: 1px solid var(--color-border-primary, rgba(148,163,184,.25));
    border-radius: 12px;
    overflow: hidden;
  }
  .hdr {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    padding: 10px 12px;
    background: var(--color-background-tertiary, rgba(15,23,42,.65));
    border-bottom: 1px solid var(--color-border-primary, rgba(148,163,184,.2));
  }
  .brand { display: flex; align-items: center; gap: 10px; min-width: 0; }
  .avatar { flex: 0 0 auto; display: flex; }
  .title-row { display: flex; align-items: center; flex-wrap: wrap; gap: 6px; }
  .title { font-weight: 700; font-size: 14px; }
  .sub { font-size: 11.5px; color: var(--color-text-secondary, #94a3b8); overflow: hidden; text-overflow: ellipsis; }
  .body { padding: 10px 12px; display: flex; flex-direction: column; gap: 10px; }
  .pill {
    display: inline-flex; align-items: center; padding: 1px 7px; border-radius: 999px;
    font-size: 10.5px; font-weight: 600; letter-spacing: .02em;
  }
  .pill-ok { background: rgba(16,185,129,.16); color: var(--color-text-success, #34d399); border: 1px solid rgba(52,211,153,.35); }
  .pill-warn { background: rgba(245,158,11,.16); color: var(--color-text-warning, #fbbf24); border: 1px solid rgba(251,191,36,.35); }
  .pill-bad { background: rgba(239,68,68,.16); color: var(--color-text-danger, #f87171); border: 1px solid rgba(248,113,113,.35); }
  .pill-info { background: rgba(56,189,248,.16); color: var(--color-text-info, #38bdf8); border: 1px solid rgba(56,189,248,.35); }
  .pill-muted { background: rgba(148,163,184,.14); color: var(--color-text-secondary, #94a3b8); border: 1px solid rgba(148,163,184,.25); }
  .stats { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 8px; }
  @media (max-width: 520px) { .stats { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
  .stat {
    padding: 8px 10px; border-radius: 8px;
    background: var(--color-background-primary, rgba(2,6,23,.45));
    border: 1px solid var(--color-border-primary, rgba(148,163,184,.18));
  }
  .stat-val { font-size: 18px; font-weight: 700; }
  .stat-lbl { font-size: 11px; color: var(--color-text-secondary, #94a3b8); }
  .txt-warn { color: var(--color-text-warning, #fbbf24); }
  .txt-bad { color: var(--color-text-danger, #f87171); }
  .sec { display: flex; flex-direction: column; gap: 6px; }
  .sec-title { font-size: 11px; font-weight: 700; text-transform: uppercase; letter-spacing: .04em; color: var(--color-text-secondary, #94a3b8); }
  .grid2 { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 10px; }
  @media (max-width: 520px) { .grid2 { grid-template-columns: 1fr; } }
  .list { margin: 0; padding-left: 16px; display: flex; flex-direction: column; gap: 4px; }
  .alert-item {
    list-style: none; margin-left: -16px; padding: 6px 8px; border-radius: 7px;
    background: rgba(245,158,11,.1); border: 1px solid rgba(245,158,11,.3);
    color: var(--color-text-primary, #fef3c7); font-size: 12px;
  }
  .ok-banner {
    padding: 7px 10px; border-radius: 8px; font-size: 12px;
    background: rgba(16,185,129,.12); border: 1px solid rgba(52,211,153,.3);
    color: var(--color-text-success, #34d399);
  }
  .rules { display: flex; flex-direction: column; gap: 6px; }
  .rule-row {
    padding: 7px 9px; border-radius: 8px;
    background: var(--color-background-primary, rgba(2,6,23,.45));
    border: 1px solid var(--color-border-primary, rgba(148,163,184,.18));
  }
  .rule-hdr { display: flex; align-items: center; flex-wrap: wrap; gap: 6px; margin-bottom: 3px; }
  .rule-fact { font-size: 12.5px; }
  .muted { font-size: 11.5px; color: var(--color-text-secondary, #94a3b8); }
  code {
    font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
    font-size: 11.5px; padding: 1px 4px; border-radius: 4px;
    background: rgba(148,163,184,.14);
  }
  .chip-group { display: flex; flex-wrap: wrap; align-items: center; gap: 5px; }
  .chip-lbl { font-size: 11.5px; font-weight: 600; color: var(--color-text-secondary, #94a3b8); }
  .chip {
    cursor: pointer; border: 1px solid rgba(45,212,191,.35); background: rgba(45,212,191,.1);
    color: var(--color-text-primary, #e2e8f0); border-radius: 999px; padding: 2px 9px; font-size: 11.5px;
  }
  .chip:hover { background: rgba(45,212,191,.22); }
  .btn {
    cursor: pointer; border: 1px solid var(--color-border-primary, rgba(148,163,184,.35));
    background: var(--color-background-primary, rgba(15,23,42,.8));
    color: var(--color-text-primary, #e2e8f0); border-radius: 7px; padding: 4px 10px; font-size: 11.5px; font-weight: 600;
  }
  .btn:hover { border-color: #2dd4bf; }
  .btn-primary {
    border-color: rgba(45,212,191,.55); background: rgba(45,212,191,.16);
    color: var(--color-text-primary, #f0fdfa);
  }
  .btn-primary:hover { background: rgba(45,212,191,.28); }
  .btn-danger {
    border-color: rgba(248,113,113,.55); background: rgba(239,68,68,.18);
    color: var(--color-text-danger, #fca5a5);
  }
  .btn-danger:hover { background: rgba(239,68,68,.3); }
  .repo-pill {
    display: inline-flex; align-items: center; gap: 4px;
    padding: 1px 6px 1px 8px; border-radius: 999px;
    font-size: 11px; font-weight: 600;
    background: rgba(148,163,184,.14); color: var(--color-text-primary, #e2e8f0);
    border: 1px solid rgba(148,163,184,.28);
  }
  .repo-x {
    cursor: pointer; border: none; background: transparent; padding: 0 2px;
    color: var(--color-text-secondary, #94a3b8); font-size: 13px; line-height: 1;
  }
  .repo-x:hover { color: var(--color-text-danger, #f87171); }
  .switcher {
    display: flex; flex-direction: column; gap: 8px;
    padding: 8px 10px; border-radius: 9px;
    background: var(--color-background-primary, rgba(2,6,23,.45));
    border: 1px solid var(--color-border-primary, rgba(148,163,184,.22));
  }
  .switcher-bar { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; }
  .switcher-lbl { font-size: 11px; font-weight: 700; text-transform: uppercase; letter-spacing: .04em; color: var(--color-text-secondary, #94a3b8); }
  .sel, .inp {
    background: var(--color-background-secondary, #0f172a);
    color: var(--color-text-primary, #e2e8f0);
    border: 1px solid var(--color-border-primary, rgba(148,163,184,.35));
    border-radius: 7px; padding: 4px 8px; font-size: 12px;
  }
  .sel { min-width: 140px; flex: 1 1 150px; }
  .inp { flex: 1 1 180px; }
  .inp-sm { flex: 0 1 140px; }
  .panel-box {
    padding-top: 8px; border-top: 1px solid var(--color-border-primary, rgba(148,163,184,.18));
    display: flex; flex-direction: column; gap: 6px;
  }
  .panel-row { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; }
  .chk { display: inline-flex; align-items: center; gap: 4px; font-size: 11.5px; color: var(--color-text-secondary, #94a3b8); cursor: pointer; }
  .err-inline { font-size: 11.5px; color: var(--color-text-danger, #f87171); }
  .raw { margin: 0; font-size: 11px; overflow-x: auto; }
</style>
</head>
<body>
<div id="root"></div>
<script type="module">${js}</script>
</body>
</html>
`;

mkdirSync(dirname(outPath), { recursive: true });
writeFileSync(outPath, html, "utf8");
console.log(`Built ${outPath} (${Buffer.byteLength(html)} bytes)`);
