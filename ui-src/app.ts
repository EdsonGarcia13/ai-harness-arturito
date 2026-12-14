import {
  App,
  applyDocumentTheme,
  applyHostStyleVariables,
} from "@modelcontextprotocol/ext-apps";

type ProjectEntry = {
  name: string;
  profile: string;
  active: boolean;
  model?: string;
};

type DashboardData = {
  semantic_available?: boolean;
  index_warning?: string;
  index?: { computed: number; windows: number };
  edit_revision?: string;
  kind: "dashboard";
  project_name?: string;
  profile: string;
  model?: string;
  healthy: boolean;
  can_switch?: boolean;
  projects?: ProjectEntry[];
  reviewed_rules: number;
  observed_rules?: string[];
  stale_rules?: string[];
  unverified_rules?: string[];
  drifted_checks?: Array<{ name: string; file: string; error?: string }>;
  drifted_watches?: Array<{
    name: string;
    added?: string[];
    modified?: string[];
    removed?: string[];
    error?: string;
  }>;
  duplicate_headings?: string[];
  topology_issues?: string[];
  services?: string[];
  events?: string[];
  topics?: string[];
  repos?: string[];
};

type ImpactData = {
  kind: "service" | "event" | "topic";
  target: string;
  owner?: string;
  repo?: string;
  language?: string;
  migration_state?: string;
  external_refs?: string[];
  sync_downstream?: Array<{
    path: string[];
    owner: string;
    protocol?: string;
    endpoint?: string;
    migration_state?: string;
    replaced_by_event?: string;
  }>;
  sync_upstream?: Array<{
    service: string;
    owner: string;
    protocol?: string;
    endpoint?: string;
    migration_state?: string;
    replaced_by_event?: string;
  }>;
  produces?: Array<{
    topic: string;
    event: string;
    partition_key?: string;
    outbox?: boolean;
    consumers?: Array<{
      service: string;
      consumer_group?: string;
      idempotency_key?: string;
      dlq?: string;
    }>;
  }>;
  consumes?: Array<{
    topic: string;
    event: string;
    consumer_group?: string;
    idempotency_key?: string;
    dlq?: string;
    producers?: Array<{ service: string; outbox?: boolean }>;
  }>;
  producers?: Array<{
    service: string;
    owner: string;
    topic: string;
    event: string;
    partition_key?: string;
    outbox?: boolean;
  }>;
  consumers?: Array<{
    service: string;
    owner: string;
    topic: string;
    event: string;
    consumer_group?: string;
    idempotency_key?: string;
    dlq?: string;
  }>;
  replaced_sync_calls?: Array<{
    service: string;
    endpoint?: string;
    migration_state?: string;
  }>;
  rules?: Array<{
    key: string;
    state: string;
    fact?: string;
    exception?: string;
    needs_test?: boolean;
  }>;
  neighbor_rules?: Array<{
    service: string;
    relation: string;
    key: string;
    state: string;
    fact?: string;
    exception?: string;
    needs_test?: boolean;
  }>;
  contracts?: Array<{
    entity: string;
    source: string;
    heading: string;
    ref: string;
    preview: string;
  }>;
  warnings?: string[];
};

type RouteOrRecallData = {
  mode?: string;
  reason?: string;
  topology_targets?: string[];
  facts?: Array<{
    key: string;
    state: string;
    fact?: string;
    exception?: string;
    source?: string;
    test?: string;
    needs_test?: boolean;
    refs?: string;
  }>;
  more?: boolean;
};

type EvidenceData = {
  matches?: Array<{
    source: string;
    heading: string;
    ref: string;
    preview: string;
    truncated?: boolean;
  }>;
  more?: boolean;
};

const MASCOT_SVG = `<svg viewBox="0 0 64 64" width="38" height="38" aria-label="Arturito" xmlns="http://www.w3.org/2000/svg">
  <defs>
    <linearGradient id="rim" x1="0" y1="0" x2="1" y2="1">
      <stop offset="0%" stop-color="#2dd4bf"/>
      <stop offset="100%" stop-color="#f59e0b"/>
    </linearGradient>
    <linearGradient id="body" x1="0" y1="0" x2="0" y2="1">
      <stop offset="0%" stop-color="#334155"/>
      <stop offset="100%" stop-color="#1e293b"/>
    </linearGradient>
  </defs>
  <rect x="2" y="2" width="60" height="60" rx="14" fill="#0f172a" stroke="url(#rim)" stroke-width="2.2"/>
  <path d="M32 16 C32 11 37 11 36 8 C35 5 29 6 31 3" fill="none" stroke="#f59e0b" stroke-width="2.4" stroke-linecap="round"/>
  <rect x="7" y="27" width="6" height="10" rx="2" fill="#94a3b8"/>
  <rect x="51" y="27" width="6" height="10" rx="2" fill="#94a3b8"/>
  <rect x="13" y="17" width="38" height="32" rx="9" fill="url(#body)" stroke="#2dd4bf" stroke-width="1.6"/>
  <rect x="18" y="22" width="28" height="20" rx="5" fill="#090d16"/>
  <rect x="22" y="26" width="7" height="7" rx="2" fill="#38bdf8"/>
  <rect x="35" y="26" width="7" height="7" rx="2" fill="#38bdf8"/>
  <circle cx="24.5" cy="28.5" r="1.4" fill="#fef3c7"/>
  <circle cx="37.5" cy="28.5" r="1.4" fill="#fef3c7"/>
  <path d="M27 36 Q32 40 37 36" fill="none" stroke="#f59e0b" stroke-width="2.2" stroke-linecap="round"/>
  <rect x="22" y="50" width="7" height="4" rx="2" fill="#2dd4bf"/>
  <rect x="35" y="50" width="7" height="4" rx="2" fill="#f59e0b"/>
</svg>`;

const root = document.getElementById("root")!;
const app = new App({ name: "Arturito", version: "0.4.0" }, {});
let lastDashboard: DashboardData | null = null;
let canCallServer = false;
let activePanel: "none" | "new" | "link" | "repo" = "none";
let pendingRemoveRepo = "";
let panelError = "";

function esc(s: unknown): string {
  return String(s ?? "")
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;");
}

function pill(text: string, tone: "ok" | "warn" | "bad" | "info" | "muted" = "muted"): string {
  return `<span class="pill pill-${tone}">${esc(text)}</span>`;
}

function stateTone(state: string): "ok" | "warn" | "bad" | "muted" {
  if (state === "reviewed") return "ok";
  if (state === "observed") return "warn";
  if (state === "stale" || state === "unverified" || state === "missing") return "bad";
  return "muted";
}

function renderShell(title: string, subtitle: string, badgesHtml: string, bodyHtml: string, actionsHtml = ""): void {
  root.innerHTML = `
    <div class="card">
      <header class="hdr">
        <div class="brand">
          <div class="avatar">${MASCOT_SVG}</div>
          <div>
            <div class="title-row">
              <span class="title">${esc(title)}</span>
              ${badgesHtml}
            </div>
            <div class="sub">${esc(subtitle)}</div>
          </div>
        </div>
        <div class="actions">${actionsHtml}</div>
      </header>
      <main class="body">${bodyHtml}</main>
    </div>
  `;
}

function renderLoading(args: Record<string, unknown> | undefined): void {
  const hint = args?.target || args?.query || args?.keys || args?.task || "checking verified local evidence...";
  renderShell("Arturito", `Bzz-click! Inspecting: ${String(hint)}`, pill("WORKING", "info"), `<div class="muted">Verifying SHA-256 digests and project context...</div>`);
}

function renderDashboard(d: DashboardData): void {
  if (lastDashboard !== d) pendingRemoveRepo = "";
  lastDashboard = d;
  const projectLabel = d.project_name || "default";
  const modelPill = d.model === "gemma2" ? pill("FULL · GEMMA2", "info") : pill("CORE · GO", "muted");
  const healthPill = d.healthy ? pill("HEALTHY", "ok") : pill("ATTENTION", "warn");
  const badges = [pill("PROJECT: " + projectLabel, "ok"), modelPill, healthPill].join(" ");
  const refreshBtn = canCallServer ? `<button class="btn" id="btn-refresh">Refresh</button>` : "";
  const obsCount = d.observed_rules?.length ?? 0;
  const staleCount = (d.stale_rules?.length ?? 0) + (d.unverified_rules?.length ?? 0);
  const driftCount = (d.drifted_checks?.length ?? 0) + (d.drifted_watches?.length ?? 0);

  const alerts: string[] = [];
  for (const w of d.drifted_watches ?? []) {
    const parts: string[] = [];
    if (w.added?.length) parts.push(`+${w.added.length} added (${w.added.slice(0, 2).join(", ")})`);
    if (w.modified?.length) parts.push(`~${w.modified.length} modified`);
    if (w.removed?.length) parts.push(`-${w.removed.length} removed`);
    if (w.error) parts.push(w.error);
    alerts.push(`Watch "${w.name}": ${parts.join(" · ") || "drifted"}`);
  }
  for (const c of d.drifted_checks ?? []) {
    alerts.push(`Check "${c.name}" (${c.file}): ${c.error || "modified"}`);
  }
  for (const k of d.stale_rules ?? []) alerts.push(`Rule "${k}" is STALE — review source/test before reuse`);
  for (const k of d.observed_rules ?? []) alerts.push(`Rule "${k}" is OBSERVED — needs characterization test`);
  for (const h of d.duplicate_headings ?? []) alerts.push(`Duplicate heading: ${h}`);
  if (d.index_warning) alerts.push(`Index pending. ${d.index_warning}`);
  for (const t of d.topology_issues ?? []) alerts.push(`Topology: ${t}`);

  const chips = (items: string[] | undefined, kind: string) =>
    items && items.length
      ? items.map((x) => `<button class="chip" data-impact="${esc(x)}" title="Trace ${esc(kind)}">${esc(x)}</button>`).join("")
      : `<span class="muted">None configured yet</span>`;

  let switcherHtml = "";
  if (d.can_switch && canCallServer) {
    const options = (d.projects ?? [])
      .map((p) => `<option value="${esc(p.name)}" ${p.active ? "selected" : ""}>${esc(p.name)}${p.active ? " (active)" : ""}</option>`)
      .join("");
    const newForm =
      activePanel === "new"
        ? `<div class="panel-box">
            <div class="panel-row">
              <input id="inp-proj-name" class="inp" type="text" placeholder="Project name (e.g. orders-kafka)" />
              <label class="chk"><input id="chk-proj-sem" type="checkbox" ${d.semantic_available ? "checked" : ""} /> Local Gemma search and repository indexing</label>
              <button class="btn btn-primary" id="btn-create-go">Create &amp; Select</button>
              <button class="btn" id="btn-panel-cancel">Cancel</button>
            </div>
            ${panelError ? `<div class="err-inline">${esc(panelError)}</div>` : ""}
          </div>`
        : "";
    const linkForm =
      activePanel === "link"
        ? `<div class="panel-box">
            <div class="panel-row">
              <input id="inp-link-name" class="inp inp-sm" type="text" placeholder="Short name (optional)" />
              <input id="inp-link-path" class="inp" type="text" placeholder="Select or paste existing .profile.json" />
              <button class="btn" id="btn-link-browse">Browse...</button>
              <button class="btn btn-primary" id="btn-link-go">Link &amp; Select</button>
              <button class="btn" id="btn-panel-cancel">Cancel</button>
            </div>
            ${panelError ? `<div class="err-inline">${esc(panelError)}</div>` : ""}
          </div>`
        : "";
    const repoForm =
      activePanel === "repo"
        ? `<div class="panel-box">
            <div class="panel-row">
              <input id="inp-repo-path" class="inp" type="text" placeholder="Select or paste local repo folder" />
              <button class="btn" id="btn-repo-browse">Browse...</button>
              <input id="inp-repo-name" class="inp inp-sm" type="text" placeholder="Short name (optional)" />
              <button class="btn btn-primary" id="btn-repo-go">Add &amp; Auto-Scan</button>
              <button class="btn" id="btn-panel-cancel">Cancel</button>
            </div>
            <div class="muted">Scans for contracts and creates watches. Gemma projects index supported identifiers locally. Observations require review before use as rules.</div>
            ${panelError ? `<div class="err-inline">${esc(panelError)}</div>` : ""}
          </div>`
        : "";
    switcherHtml = `
      <section class="switcher">
        <div class="switcher-bar">
          <label class="switcher-lbl" for="sel-project">Active Project</label>
          <select id="sel-project" class="sel">${options}</select>
          <button class="btn btn-primary" id="btn-new-proj">+ New Project</button>
          <button class="btn btn-primary" id="btn-add-repo">+ Add Repo</button>
          <button class="btn" id="btn-link-proj">Link Profile</button>
        </div>
        ${newForm}
        ${repoForm}
        ${linkForm}
      </section>
    `;
  }

  const repoChips = d.repos?.length
    ? d.repos
        .map((r) =>
          d.can_switch && canCallServer
            ? `<span class="repo-pill">${esc(r)} <button class="repo-x" data-remove-repo="${esc(r)}" title="Remove ${esc(r)} from this project">&times;</button></span>`
            : pill(r, "muted")
        )
        .join(" ")
    : `<span class="muted">Click + Add Repo to connect a microservice</span>`;

  const confirmRemoveHtml =
    pendingRemoveRepo && d.can_switch && canCallServer
      ? `<div class="panel-box"><div class="panel-row"><span class="muted">Remove repo <strong>${esc(pendingRemoveRepo)}</strong> and its own watches from this project?</span><button class="btn btn-danger" id="btn-confirm-remove">Remove</button><button class="btn" id="btn-cancel-remove">Cancel</button></div></div>`
      : "";

  const body = `
    ${switcherHtml}
    ${d.index ? `<div class="muted">Local index · ${Number(d.index.windows)} windows · ${Number(d.index.computed)} newly embedded</div>` : ""}
    <div class="stats">
      <div class="stat"><div class="stat-val">${d.reviewed_rules}</div><div class="stat-lbl">Reviewed Rules</div></div>
      <div class="stat"><div class="stat-val ${obsCount ? "txt-warn" : ""}">${obsCount}</div><div class="stat-lbl">Observed (Needs Test)</div></div>
      <div class="stat"><div class="stat-val ${staleCount ? "txt-bad" : ""}">${staleCount}</div><div class="stat-lbl">Stale / Unverified</div></div>
      <div class="stat"><div class="stat-val ${driftCount ? "txt-bad" : ""}">${driftCount}</div><div class="stat-lbl">Schema / Watch Drift</div></div>
    </div>
    ${
      alerts.length
        ? `<section class="sec"><div class="sec-title">Alerts &amp; Drift Guardrails</div><ul class="list">${alerts
            .map((a) => `<li class="alert-item">${esc(a)}</li>`)
            .join("")}</ul></section>`
        : `<section class="sec"><div class="ok-banner">All watched schemas, rules, headings, and topology checks are clean.</div></section>`
    }
    <section class="sec">
      <div class="sec-title">Distributed Topology Explorer ${canCallServer ? "(click to trace blast radius)" : ""}</div>
      <div class="chip-group"><span class="chip-lbl">Repos:</span> ${repoChips}</div>
      ${confirmRemoveHtml}
      <div class="chip-group"><span class="chip-lbl">Services:</span> ${chips(d.services, "service")}</div>
      <div class="chip-group"><span class="chip-lbl">Events:</span> ${chips(d.events, "event")}</div>
      <div class="chip-group"><span class="chip-lbl">Topics:</span> ${chips(d.topics, "topic")}</div>
    </section>
  `;

  renderShell("Arturito", d.profile || "Local Plugin Workspace", badges, body, refreshBtn);

  document.getElementById("btn-refresh")?.addEventListener("click", async () => {
    await refreshDashboard();
  });
  document.getElementById("sel-project")?.addEventListener("change", async (e) => {
    const name = (e.target as HTMLSelectElement).value;
    if (!name) return;
    panelError = "";
    activePanel = "none";
    pendingRemoveRepo = "";
    renderLoading({ target: `switching to ${name}` });
    try {
      const res = await app.callServerTool({ name: "arturito_app_switch_profile", arguments: { name } });
      if (res.isError) {
        panelError = extractToolError(res);
        renderDashboard(d);
        return;
      }
      renderPayload(res.structuredContent);
    } catch (err) {
      renderError(String(err));
    }
  });
  document.getElementById("btn-new-proj")?.addEventListener("click", () => {
    panelError = "";
    activePanel = activePanel === "new" ? "none" : "new";
    renderDashboard(d);
    document.getElementById("inp-proj-name")?.focus();
  });
  document.getElementById("btn-add-repo")?.addEventListener("click", () => {
    panelError = "";
    activePanel = activePanel === "repo" ? "none" : "repo";
    renderDashboard(d);
    document.getElementById("inp-repo-path")?.focus();
  });
  document.getElementById("btn-repo-browse")?.addEventListener("click", async (e) => {
    const btn = e.currentTarget as HTMLButtonElement;
    btn.disabled = true;
    btn.textContent = "Opening...";
    try {
      const res = await app.callServerTool({
        name: "arturito_app_pick_directory",
        arguments: { title: "Select local repository folder" },
      });
      if (res.isError) {
        panelError = extractToolError(res);
        renderDashboard(d);
        return;
      }
      const picked = res.structuredContent as { path?: string; cancelled?: boolean } | undefined;
      if (picked?.path) {
        const pathInput = document.getElementById("inp-repo-path") as HTMLInputElement | null;
        const nameInput = document.getElementById("inp-repo-name") as HTMLInputElement | null;
        if (pathInput) pathInput.value = picked.path;
        if (nameInput && !nameInput.value.trim()) {
          const base = picked.path.replace(/[\\/]+$/, "").split(/[\\/]/).pop() || "";
          nameInput.value = base;
        }
      }
    } catch (err) {
      panelError = String(err);
      renderDashboard(d);
      return;
    } finally {
      btn.disabled = false;
      btn.textContent = "Browse...";
    }
  });
  document.getElementById("btn-link-browse")?.addEventListener("click", async (e) => {
    const btn = e.currentTarget as HTMLButtonElement;
    btn.disabled = true;
    btn.textContent = "Opening...";
    try {
      const res = await app.callServerTool({
        name: "arturito_app_pick_file",
        arguments: { title: "Select Arturito profile (.profile.json)" },
      });
      if (res.isError) {
        panelError = extractToolError(res);
        renderDashboard(d);
        return;
      }
      const picked = res.structuredContent as { path?: string; cancelled?: boolean } | undefined;
      if (picked?.path) {
        const pathInput = document.getElementById("inp-link-path") as HTMLInputElement | null;
        if (pathInput) pathInput.value = picked.path;
      }
    } catch (err) {
      panelError = String(err);
      renderDashboard(d);
      return;
    } finally {
      btn.disabled = false;
      btn.textContent = "Browse...";
    }
  });
  document.getElementById("btn-repo-go")?.addEventListener("click", async () => {
    const path = (document.getElementById("inp-repo-path") as HTMLInputElement | null)?.value?.trim() || "";
    const name = (document.getElementById("inp-repo-name") as HTMLInputElement | null)?.value?.trim() || "";
    if (!path) {
      panelError = "Paste the full path to a local repository directory.";
      renderDashboard(d);
      return;
    }
    try {
      const res = await app.callServerTool({ name: "arturito_app_add_repo", arguments: { path, name, edit_revision: d.edit_revision } });
      if (res.isError) {
        panelError = extractToolError(res);
        renderDashboard(d);
        return;
      }
      panelError = "";
      activePanel = "none";
      renderPayload(res.structuredContent);
    } catch (err) {
      panelError = String(err);
      renderDashboard(d);
    }
  });
  document.getElementById("btn-link-proj")?.addEventListener("click", () => {
    panelError = "";
    activePanel = activePanel === "link" ? "none" : "link";
    renderDashboard(d);
    document.getElementById("inp-link-path")?.focus();
  });
  document.getElementById("btn-panel-cancel")?.addEventListener("click", () => {
    panelError = "";
    activePanel = "none";
    renderDashboard(d);
  });
  document.getElementById("btn-create-go")?.addEventListener("click", async () => {
    const name = (document.getElementById("inp-proj-name") as HTMLInputElement | null)?.value?.trim() || "";
    const semantic = Boolean((document.getElementById("chk-proj-sem") as HTMLInputElement | null)?.checked);
    if (!name) {
      panelError = "Enter a project name (e.g. orders-kafka).";
      renderDashboard(d);
      return;
    }
    try {
      const res = await app.callServerTool({ name: "arturito_app_create_project", arguments: { name, semantic } });
      if (res.isError) {
        panelError = extractToolError(res);
        renderDashboard(d);
        return;
      }
      panelError = "";
      activePanel = "none";
      renderPayload(res.structuredContent);
    } catch (err) {
      panelError = String(err);
      renderDashboard(d);
    }
  });
  document.getElementById("btn-link-go")?.addEventListener("click", async () => {
    const name = (document.getElementById("inp-link-name") as HTMLInputElement | null)?.value?.trim() || "";
    const profile = (document.getElementById("inp-link-path") as HTMLInputElement | null)?.value?.trim() || "";
    if (!profile) {
      panelError = "Paste the full path to an existing .profile.json file.";
      renderDashboard(d);
      return;
    }
    try {
      const res = await app.callServerTool({ name: "arturito_app_link_profile", arguments: { name, profile } });
      if (res.isError) {
        panelError = extractToolError(res);
        renderDashboard(d);
        return;
      }
      panelError = "";
      activePanel = "none";
      renderPayload(res.structuredContent);
    } catch (err) {
      panelError = String(err);
      renderDashboard(d);
    }
  });
  if (canCallServer) {
    root.querySelectorAll<HTMLButtonElement>("[data-remove-repo]").forEach((btn) => {
      btn.addEventListener("click", () => {
        pendingRemoveRepo = btn.dataset.removeRepo || "";
        panelError = "";
        renderDashboard(d);
      });
    });
    document.getElementById("btn-cancel-remove")?.addEventListener("click", () => {
      pendingRemoveRepo = "";
      renderDashboard(d);
    });
    document.getElementById("btn-confirm-remove")?.addEventListener("click", async () => {
      const target = pendingRemoveRepo;
      if (!target) return;
      try {
        const res = await app.callServerTool({ name: "arturito_app_remove_repo", arguments: { name: target, edit_revision: d.edit_revision } });
        if (res.isError) {
          panelError = extractToolError(res);
          pendingRemoveRepo = "";
          renderDashboard(d);
          return;
        }
        pendingRemoveRepo = "";
        panelError = "";
        renderPayload(res.structuredContent);
      } catch (err) {
        panelError = String(err);
        pendingRemoveRepo = "";
        renderDashboard(d);
      }
    });
    root.querySelectorAll<HTMLButtonElement>("[data-impact]").forEach((btn) => {
      btn.addEventListener("click", async () => {
        const target = btn.dataset.impact;
        if (!target) return;
        renderLoading({ target });
        try {
          const res = await app.callServerTool({ name: "arturito_app_impact", arguments: { target } });
          if (res.structuredContent) {
            renderPayload(res.structuredContent);
          }
        } catch (err) {
          renderError(String(err));
        }
      });
    });
  }
}

function extractToolError(res: { content?: Array<{ type: string; text?: string }> }): string {
  return (res.content ?? [])
    .map((c) => (c.type === "text" ? c.text ?? "" : ""))
    .join(" ")
    .trim() || "Action failed";
}

function renderImpact(d: ImpactData): void {
  const badges = [
    pill(d.kind.toUpperCase(), "info"),
    d.migration_state ? pill(d.migration_state, "warn") : "",
    d.language ? pill(d.language, "muted") : "",
  ].join(" ");
  const sub = [d.owner ? `Owner: ${d.owner}` : "", d.repo ? `Repo: ${d.repo}` : "", d.external_refs?.join(", ") || ""]
    .filter(Boolean)
    .join(" · ") || "Distributed blast-radius map";
  const backBtn = lastDashboard ? `<button class="btn" id="btn-back">Back</button>` : "";

  const sections: string[] = [];

  if (d.warnings?.length) {
    sections.push(
      `<section class="sec"><div class="sec-title">EDA &amp; Migration Warnings</div><ul class="list">${d.warnings
        .map((w) => `<li class="alert-item">${esc(w)}</li>`)
        .join("")}</ul></section>`
    );
  }

  if (d.sync_upstream?.length || d.sync_downstream?.length) {
    const up = (d.sync_upstream ?? [])
      .map(
        (u) =>
          `<li><strong>${esc(u.service)}</strong> (${esc(u.owner)}) ${u.endpoint ? `<code>${esc(u.endpoint)}</code>` : ""} ${
            u.replaced_by_event ? pill("-> " + u.replaced_by_event, "info") : ""
          }</li>`
      )
      .join("");
    const down = (d.sync_downstream ?? [])
      .map(
        (x) =>
          `<li><code>${esc(x.path.join(" -> "))}</code> (${esc(x.owner)}) ${
            x.replaced_by_event ? pill("-> " + x.replaced_by_event, "info") : ""
          }</li>`
      )
      .join("");
    sections.push(`
      <section class="sec grid2">
        <div><div class="sec-title">Upstream Sync Callers</div>${up ? `<ul class="list">${up}</ul>` : `<div class="muted">None</div>`}</div>
        <div><div class="sec-title">Downstream Sync Deps</div>${down ? `<ul class="list">${down}</ul>` : `<div class="muted">None</div>`}</div>
      </section>
    `);
  }

  if (d.produces?.length || d.consumes?.length) {
    const prod = (d.produces ?? [])
      .map(
        (p) =>
          `<li><strong>${esc(p.event)}</strong> on <code>${esc(p.topic)}</code> ${p.outbox ? pill("outbox", "ok") : pill("no outbox", "warn")} ${
            p.partition_key ? pill("key:" + p.partition_key, "muted") : ""
          }<div class="muted">Consumers: ${
            p.consumers?.length ? p.consumers.map((c) => esc(c.service)).join(", ") : "none"
          }</div></li>`
      )
      .join("");
    const cons = (d.consumes ?? [])
      .map(
        (c) =>
          `<li><strong>${esc(c.event)}</strong> from <code>${esc(c.topic)}</code> ${
            c.idempotency_key ? pill("dedup:" + c.idempotency_key, "ok") : pill("no dedup", "bad")
          } ${c.dlq ? pill("dlq:" + c.dlq, "info") : pill("no dlq", "warn")}</li>`
      )
      .join("");
    sections.push(`
      <section class="sec grid2">
        <div><div class="sec-title">Kafka Produces</div>${prod ? `<ul class="list">${prod}</ul>` : `<div class="muted">None</div>`}</div>
        <div><div class="sec-title">Kafka Consumes</div>${cons ? `<ul class="list">${cons}</ul>` : `<div class="muted">None</div>`}</div>
      </section>
    `);
  }

  if (d.producers?.length || d.consumers?.length) {
    const prod = (d.producers ?? [])
      .map(
        (p) =>
          `<li><strong>${esc(p.service)}</strong> (${esc(p.owner)}) ${p.outbox ? pill("outbox", "ok") : pill("no outbox", "warn")} ${
            p.partition_key ? pill("key:" + p.partition_key, "muted") : ""
          }</li>`
      )
      .join("");
    const cons = (d.consumers ?? [])
      .map(
        (c) =>
          `<li><strong>${esc(c.service)}</strong> (${esc(c.owner)}) ${
            c.idempotency_key ? pill("dedup:" + c.idempotency_key, "ok") : pill("no dedup", "bad")
          } ${c.dlq ? pill("dlq:" + c.dlq, "info") : pill("no dlq", "warn")}</li>`
      )
      .join("");
    sections.push(`
      <section class="sec grid2">
        <div><div class="sec-title">Producers</div>${prod ? `<ul class="list">${prod}</ul>` : `<div class="muted">None</div>`}</div>
        <div><div class="sec-title">Consumers</div>${cons ? `<ul class="list">${cons}</ul>` : `<div class="muted">None</div>`}</div>
      </section>
    `);
  }

  if (d.rules?.length) {
    sections.push(
      `<section class="sec"><div class="sec-title">Linked Rules</div><div class="rules">${d.rules
        .map(
          (r) =>
            `<div class="rule-row"><div class="rule-hdr"><code>${esc(r.key)}</code> ${pill(r.state, stateTone(r.state))} ${
              r.needs_test ? pill("needs test", "warn") : ""
            }</div>${r.fact ? `<div class="rule-fact">${esc(r.fact)}</div>` : ""}${
              r.exception ? `<div class="muted">Exception: ${esc(r.exception)}</div>` : ""
            }</div>`
        )
        .join("")}</div></section>`
    );
  }

  if (d.neighbor_rules?.length) {
    sections.push(
      `<section class="sec"><div class="sec-title">1-Hop Neighbor Rules</div><div class="rules">${d.neighbor_rules
        .map(
          (r) =>
            `<div class="rule-row"><div class="rule-hdr"><strong>${esc(r.service)}</strong> ${pill(r.relation, "info")} <code>${esc(r.key)}</code> ${pill(
              r.state,
              stateTone(r.state)
            )} ${r.needs_test ? pill("needs test", "warn") : ""}</div>${
              r.fact ? `<div class="rule-fact">${esc(r.fact)}</div>` : ""
            }${r.exception ? `<div class="muted">Exception: ${esc(r.exception)}</div>` : ""}</div>`
        )
        .join("")}</div></section>`
    );
  }

  if (d.contracts?.length) {
    sections.push(
      `<section class="sec"><div class="sec-title">Related Vault Contracts</div><div class="rules">${d.contracts
        .map(
          (c) =>
            `<div class="rule-row"><div class="rule-hdr">${pill(c.entity, "info")} <strong>${esc(c.heading)}</strong> <code>${esc(
              c.source
            )}</code> ${pill("ref:" + c.ref, "muted")}</div>${
              c.preview ? `<div class="rule-fact">${esc(c.preview)}</div>` : ""
            }</div>`
        )
        .join("")}</div></section>`
    );
  }

  renderShell(`Arturito · ${d.target}`, sub, badges, sections.join("") || `<div class="muted">No connections recorded.</div>`, backBtn);
  document.getElementById("btn-back")?.addEventListener("click", () => {
    if (lastDashboard) renderDashboard(lastDashboard);
  });
}

function renderRules(d: RouteOrRecallData): void {
  const modePill = d.mode ? pill(d.mode.toUpperCase(), d.mode === "preload" ? "ok" : d.mode === "skip" ? "muted" : "warn") : pill("RECALL", "info");
  const sub = d.reason ? `Route reason: ${d.reason}` : "SHA-256 verified project rules";
  const targetChips = d.topology_targets?.length
    ? `<section class="sec"><div class="sec-title">Matched Topology Targets</div><div class="chip-group">${d.topology_targets
        .map((t) =>
          canCallServer
            ? `<button class="chip" data-impact="${esc(t)}" title="Trace blast radius">${esc(t)}</button>`
            : pill(t, "info")
        )
        .join("")}</div></section>`
    : "";
  const rows = (d.facts ?? [])
    .map(
      (f) => `
      <div class="rule-row">
        <div class="rule-hdr">
          <code>${esc(f.key)}</code>
          ${pill(f.state, stateTone(f.state))}
          ${f.needs_test ? pill("needs characterization test", "warn") : ""}
          ${f.refs ? pill(f.refs, "info") : ""}
        </div>
        ${f.fact ? `<div class="rule-fact">${esc(f.fact)}</div>` : ""}
        ${f.exception ? `<div class="muted">Exception: ${esc(f.exception)}</div>` : ""}
        ${
          f.source || f.test
            ? `<div class="muted">${f.source ? `Source: <code>${esc(f.source)}</code>` : ""}${f.test ? ` · Test: <code>${esc(f.test)}</code>` : ""}</div>`
            : ""
        }
      </div>`
    )
    .join("");
  const body =
    targetChips +
    (rows ? `<div class="rules">${rows}</div>` : targetChips ? "" : `<div class="muted">No verified rules returned for this query.</div>`);
  renderShell("Arturito · Verified Memory", sub, modePill, body);
  if (canCallServer) {
    root.querySelectorAll<HTMLButtonElement>("[data-impact]").forEach((btn) => {
      btn.addEventListener("click", async () => {
        const target = btn.dataset.impact;
        if (!target) return;
        renderLoading({ target });
        try {
          const res = await app.callServerTool({ name: "arturito_app_impact", arguments: { target } });
          if (res.structuredContent) {
            renderPayload(res.structuredContent);
          }
        } catch (err) {
          renderError(String(err));
        }
      });
    });
  }
}

function renderEvidence(d: EvidenceData): void {
  const rows = (d.matches ?? [])
    .map(
      (m) => `
      <div class="rule-row">
        <div class="rule-hdr"><strong>${esc(m.heading)}</strong> <code>${esc(m.source)}</code> ${m.truncated ? pill("truncated", "warn") : ""}</div>
        <div class="rule-fact">${esc(m.preview)}</div>
      </div>`
    )
    .join("");
  renderShell("Arturito · Project Notes", `${d.matches?.length ?? 0} match(es)`, pill("VAULT", "info"), rows || `<div class="muted">No matching passages found.</div>`);
}

function renderError(msg: string): void {
  renderShell("Arturito · Alert", "Verification or drift guardrail triggered", pill("HALT", "bad"), `<div class="alert-item">${esc(msg)}</div>`);
}

function renderPayload(payload: unknown): void {
  if (!payload || typeof payload !== "object") {
    renderShell("Arturito", "Ready", pill("ONLINE", "ok"), `<div class="muted">Waiting for project query...</div>`);
    return;
  }
  const obj = payload as Record<string, unknown>;
  if (obj.kind === "dashboard") {
    renderDashboard(obj as unknown as DashboardData);
  } else if (obj.kind === "service" || obj.kind === "event" || obj.kind === "topic") {
    renderImpact(obj as unknown as ImpactData);
  } else if (Array.isArray(obj.facts) || typeof obj.mode === "string") {
    renderRules(obj as unknown as RouteOrRecallData);
  } else if (Array.isArray(obj.matches)) {
    renderEvidence(obj as unknown as EvidenceData);
  } else {
    renderShell("Arturito", "Structured response", pill("OK", "info"), `<pre class="raw">${esc(JSON.stringify(obj, null, 2))}</pre>`);
  }
}

async function refreshDashboard(): Promise<void> {
  if (!canCallServer) return;
  renderLoading({ target: "dashboard" });
  try {
    const res = await app.callServerTool({ name: "arturito_app_status", arguments: {} });
    if (res.isError) {
      renderError(JSON.stringify(res.content));
      return;
    }
    renderPayload(res.structuredContent);
  } catch (err) {
    renderError(String(err));
  }
}

// Register handlers BEFORE connect() so no initial notification is missed.
app.ontoolinput = ({ arguments: args }) => {
  renderLoading(args);
};

app.ontoolresult = (result) => {
  if (result.isError) {
    const txt = (result.content ?? [])
      .map((c: { type: string; text?: string }) => (c.type === "text" ? c.text ?? "" : ""))
      .join(" ");
    renderError(txt || "Tool returned an error");
    return;
  }
  renderPayload(result.structuredContent);
};

app.onhostcontextchanged = (ctx) => {
  if (ctx.theme) applyDocumentTheme(ctx.theme);
  if (ctx.styles?.variables) applyHostStyleVariables(ctx.styles.variables);
};

async function main() {
  renderShell("Arturito", "Plug-in Engineering Bot", pill("CONNECTING", "info"), `<div class="muted">Connecting to host...</div>`);
  await app.connect();
  const ctx = app.getHostContext();
  if (ctx?.theme) applyDocumentTheme(ctx.theme);
  if (ctx?.styles?.variables) applyHostStyleVariables(ctx.styles.variables);
  const caps = app.getHostCapabilities();
  canCallServer = Boolean(caps?.serverTools);
}

main().catch((err) => renderError(String(err)));
