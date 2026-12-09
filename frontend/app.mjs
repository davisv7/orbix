import { h, render } from "preact";
import { useState, useEffect, useCallback } from "preact/hooks";
import htm from "htm/preact";
const html = htm.bind(h);

async function j(path, opts) {
  const r = await fetch(path, { cache: "no-store", ...opts });
  if (!r.ok) throw new Error(`${path}: ${r.status}`);
  const ct = r.headers.get("content-type") || "";
  return ct.includes("json") ? r.json() : r.text();
}

/* ---------- Small utilities ---------- */
function fmtBytes(kb) {
  if (!kb) return "-";
  if (kb < 1024) return `${kb} KB`;
  return `${(kb/1024).toFixed(1)} MB`;
}
function fmtUptime(sec) {
  if (!sec) return "-";
  const d = Math.floor(sec/86400), h = Math.floor((sec%86400)/3600),
        m = Math.floor((sec%3600)/60), s = Math.floor(sec%60);
  if (d) return `${d}d ${h}h ${m}m`;
  if (h) return `${h}h ${m}m ${s}s`;
  return `${m}m ${s}s`;
}

/* ---------- Nav model ---------- */
const NAV = [
  { group: "Status",  items: [
    { id: "home",     label: "Home" },
  ]},
  { group: "Wi-Fi",   items: [
    { id: "wifi",     label: "Wireless" },
    { id: "display",  label: "Display" },
  ]},
  { group: "Network", items: [
    { id: "adblock",  label: "DNS adblock" },
    { id: "firewall", label: "Firewall" },
    { id: "wireguard",label: "WireGuard" },
  ]},
  { group: "System",  items: [
    { id: "sms",      label: "SMS" },
    { id: "logs",     label: "Logs" },
    { id: "backup",   label: "Backup/restore" },
    { id: "at",       label: "AT console" },
    { id: "upgrade",  label: "Firmware" },
  ]},
];

/* ---------- Chrome ---------- */
function Topbar({ info, health, stats }) {
  const batt = stats?.battery;
  return html`
    <div class="topbar">
      <span class="logo">orbix</span>
      <div class="chips">
        <span class="chip">UP<b>${fmtUptime(stats?.uptimeSec)}</b></span>
        <span class="chip">LOAD<b>${stats?.loadavg?.[0] ?? "—"}</b></span>
        <span class="chip">MEM<b>${stats ? fmtBytes(stats.memTotalKB - stats.memAvailKB) + "/" + fmtBytes(stats.memTotalKB) : "—"}</b></span>
        <span class="chip">BATT<b>${batt ? batt.levelPct + "%" : "—"}</b></span>
        <span class="chip">API<b>${health?.uptime ?? "—"}</b></span>
      </div>
    </div>`;
}

function Subnav() {
  return html`
    <div class="subnav">
      ${["Dashboard","Advanced","Wi-Fi","Status","Admin"].map(l => html`
        <a class=${l === "Dashboard" ? "active" : ""} href="#" onClick=${e => e.preventDefault()}>${l}</a>
      `)}
    </div>`;
}

function Sidebar({ active, onNav }) {
  return html`
    <nav class="sidebar">
      ${NAV.map(g => html`
        <div>
          <div class="sect">${g.group}</div>
          ${g.items.map(it => html`
            <a class=${active === it.id ? "active" : ""}
               href="#${it.id}"
               onClick=${e => { e.preventDefault(); onNav(it.id); }}>${it.label}</a>
          `)}
        </div>
      `)}
    </nav>`;
}

/* ---------- Pages ---------- */
function Home({ info, stats, wifi }) {
  const batt = stats?.battery || {};
  return html`
    <div class="pane">
      <h1>Dashboard</h1>
      <p>Welcome to <b>orbix</b>. Everything on this device is configured from here.</p>
    </div>
    <div class="pane">
      <h2>Live metrics</h2>
      <div class="kv">
        <div class="k">Uptime</div>       <div class="v">${fmtUptime(stats?.uptimeSec)}</div>
        <div class="k">Load (1/5/15m)</div><div class="v">${stats?.loadavg?.join(" / ") ?? "—"}</div>
        <div class="k">Memory</div>       <div class="v">${stats ? fmtBytes(stats.memTotalKB - stats.memAvailKB) + " used / " + fmtBytes(stats.memTotalKB) + " total" : "—"}</div>
        <div class="k">Cached</div>       <div class="v">${fmtBytes(stats?.memCachedKB)}</div>
        <div class="k">Battery</div>      <div class="v">${batt.levelPct ? batt.levelPct + "% @ " + (batt.voltMV/1000).toFixed(2) + "V, " + batt.tempC + "°C" : "—"}</div>
      </div>
    </div>
    <div class="pane">
      <h2>Device</h2>
      <div class="kv">
        <div class="k">Model</div>    <div class="v">${info?.model}</div>
        <div class="k">Firmware</div> <div class="v">${info?.firmware}</div>
        <div class="k">Hardware</div> <div class="v">${info?.hardware}</div>
        <div class="k">Kernel</div>   <div class="v">${info?.kernel}</div>
        <div class="k">Hostname</div> <div class="v">${info?.hostname}</div>
        <div class="k">Serial</div>   <div class="v">${info?.serialAbbr}</div>
      </div>
    </div>
    <div class="pane">
      <h2>Wi-Fi SSIDs</h2>
      <table class="table">
        <thead><tr><th>Slot</th><th>Name</th><th>SSID</th><th>Enabled</th><th>Security</th><th>Source</th></tr></thead>
        <tbody>
          ${(wifi || []).map(s => html`
            <tr>
              <td class="num">${s.slot}</td>
              <td>${s.name}</td>
              <td>${s.ssid || html`<span class="status-off">(unset)</span>`}</td>
              <td>${s.enabled
                ? html`<span class="led led-on"></span><span class="ok">yes</span>`
                : html`<span class="led led-off"></span><span class="status-off">no</span>`}</td>
              <td>${s.security}</td>
              <td style="font-family: var(--mono); font-size: 10px; color: var(--ink-mute)">${s.source}</td>
            </tr>`)}
        </tbody>
      </table>
    </div>`;
}

function Wifi({ wifi }) {
  return html`
    <div class="pane">
      <h1>Wireless</h1>
      <p>Four SSID slots: two primary bands (2.4GHz / 5GHz) and two guest APs. Guest APs
      aren't exposed in the stock UI but are plumbed into QCMAP; <b>orbix</b> surfaces them.</p>
    </div>
    <div class="pane">
      <h2>SSIDs</h2>
      <table class="table">
        <thead><tr><th>Slot</th><th>Name</th><th>SSID</th><th>Status</th><th>Security</th><th>Broadcast</th></tr></thead>
        <tbody>
          ${(wifi || []).map(s => html`
            <tr>
              <td class="num">${s.slot}</td>
              <td>${s.name}</td>
              <td>${s.ssid || html`<span class="status-off">(unset)</span>`}</td>
              <td>${s.enabled
                ? html`<span class="led led-on"></span><span class="ok">on</span>`
                : html`<span class="led led-off"></span><span class="status-off">off</span>`}</td>
              <td>${s.security}</td>
              <td>${s.broadcast ? "visible" : "hidden"}</td>
            </tr>`)}
        </tbody>
      </table>
      <p style="margin-top: 10px; color: var(--ink-mute); font-size: 10px;">
      Edit / enable / disable: coming soon. Current factory defaults are now WPA2-AES
      (was WPA/WPA2 Mixed); re-factory-resetting the device preserves this.
      </p>
    </div>`;
}

function Adblock() {
  const [text, setText] = useState("");
  const [status, setStatus] = useState({count: 0, path: ""});
  const [saving, setSaving] = useState(false);
  const [err, setErr] = useState(null);
  const load = useCallback(async () => {
    try {
      const d = await j("/api/v1/adblock");
      setText(d.text || "");
      setStatus({count: d.activeCount, path: d.path});
    } catch (e) { setErr(String(e)); }
  }, []);
  useEffect(() => { load(); }, [load]);
  const save = async () => {
    setSaving(true); setErr(null);
    try {
      const d = await j("/api/v1/adblock", {
        method: "PUT",
        headers: {"content-type": "application/json"},
        body: JSON.stringify({text}),
      });
      setStatus({count: d.activeCount, path: d.path});
    } catch (e) { setErr(String(e)); }
    setSaving(false);
  };
  return html`
    <div class="pane">
      <h1>DNS adblock</h1>
      <p>Hosts managed by <code>dnsmasq</code> via a <code>addn-hosts=</code> include.
      One entry per line, format <code>0.0.0.0 bad.example.com</code>. Lines starting
      with <code>#</code> are comments. An empty file (default) blocks nothing.</p>
      <p>File: <code style="font-family: var(--mono)">${status.path}</code> · Active entries:
      <b>${status.count}</b></p>
    </div>
    <div class="pane">
      <h2>Edit</h2>
      ${err && html`<div class="err">${err}</div>`}
      <textarea
        value=${text}
        onInput=${e => setText(e.target.value)}
        style="width: 100%; height: 300px; font-family: var(--mono); font-size: 11px; padding: 6px; border: 1px solid #8a9bb3; box-shadow: inset 1px 1px 0 #d5dce6"
      ></textarea>
      <div style="margin-top: 8px">
        <button class="btn primary" onClick=${save} disabled=${saving}>${saving ? "Saving..." : "Apply & reload dnsmasq"}</button>
        <button class="btn" onClick=${load} style="margin-left: 6px" disabled=${saving}>Revert</button>
      </div>
    </div>`;
}

function Backup() {
  const [restoreMsg, setRestoreMsg] = useState(null);
  const [err, setErr] = useState(null);
  const onFile = async (e) => {
    const file = e.target.files[0];
    if (!file) return;
    setErr(null); setRestoreMsg(null);
    try {
      const text = await file.text();
      const r = await fetch("/api/v1/config/restore", {
        method: "POST",
        headers: {"content-type": "application/json"},
        body: text,
      });
      const d = await r.json();
      if (!r.ok) { setErr(d.error || `HTTP ${r.status}`); return; }
      setRestoreMsg(`Restored: ${d.restored.join(", ") || "(nothing applied)"}`);
    } catch (e) { setErr(String(e)); }
  };
  return html`
    <div class="pane">
      <h1>Backup / restore</h1>
      <p>Download every orbix-owned setting as a JSON file. Restore on this device
      or on another RC400L to clone config. The JSON is also a valid "config as code"
      input -- hand-edit it and restore.</p>
      <p>Currently covered: DNS adblock hosts. Future: display, WiFi, WireGuard, firewall.</p>
    </div>
    <div class="pane">
      <h2>Backup</h2>
      <p>
        <a class="btn primary" href="/api/v1/config/backup" download="orbix-backup.json">
          Download backup JSON
        </a>
      </p>
    </div>
    <div class="pane">
      <h2>Restore</h2>
      <p>Select an <code>orbix-backup.json</code> file:</p>
      <input type="file" accept="application/json,.json" onChange=${onFile} />
      ${restoreMsg && html`<p class="ok" style="margin-top: 8px">${restoreMsg}</p>`}
      ${err && html`<p class="err" style="margin-top: 8px">${err}</p>`}
    </div>`;
}

function Placeholder({ id }) {
  return html`
    <div class="pane">
      <h1>${id}</h1>
      <p>Not implemented yet. Target coverage per <code>docs/SCOPE.md</code>:</p>
      <ul>
        <li>WiFi settings: edit all 4 SSIDs incl. latent guest APs</li>
        <li>SMS: threaded view, inbox + send</li>
        <li>Firewall / port forwarding / DMZ</li>
        <li>Display: screensaver toggle, pixel-art gallery, cycle time, QR behavior</li>
        <li>Signal / cell tower info / band lock / signal history</li>
        <li>Named connected clients with per-client bandwidth + block</li>
        <li>Scheduled Wi-Fi (on/off by hour / day)</li>
        <li>WireGuard client</li>
        <li>AT command console (gated by "advanced mode")</li>
        <li>API tokens for scripted access</li>
        <li>Logs + firmware upgrade</li>
      </ul>
    </div>`;
}

/* ---------- Router ---------- */
function App() {
  const [page, setPage] = useState(() => (location.hash || "#home").slice(1) || "home");
  const [health, setHealth] = useState(null);
  const [info, setInfo] = useState(null);
  const [stats, setStats] = useState(null);
  const [wifi, setWifi] = useState(null);
  const [err, setErr] = useState(null);

  useEffect(() => {
    (async () => {
      try {
        const [h, i, s, w] = await Promise.all([
          j("/api/v1/health"),
          j("/api/v1/device/info"),
          j("/api/v1/device/stats"),
          j("/api/v1/wifi/ssids"),
        ]);
        setHealth(h); setInfo(i); setStats(s); setWifi(w);
      } catch (e) { setErr(String(e)); }
    })();
    const t = setInterval(async () => {
      try {
        const [h, s] = await Promise.all([
          j("/api/v1/health"),
          j("/api/v1/device/stats"),
        ]);
        setHealth(h); setStats(s);
      } catch {}
    }, 5000);
    const onHash = () => setPage((location.hash || "#home").slice(1) || "home");
    window.addEventListener("hashchange", onHash);
    return () => { clearInterval(t); window.removeEventListener("hashchange", onHash); };
  }, []);

  const onNav = (id) => { location.hash = id; setPage(id); };

  let content;
  switch (page) {
    case "home":    content = html`<${Home}    info=${info} stats=${stats} wifi=${wifi} />`; break;
    case "wifi":    content = html`<${Wifi}    wifi=${wifi} />`; break;
    case "adblock": content = html`<${Adblock} />`; break;
    case "backup":  content = html`<${Backup} />`; break;
    default:        content = html`<${Placeholder} id=${page} />`;
  }

  return html`
    <${Topbar} info=${info} health=${health} stats=${stats} />
    <${Subnav} />
    <div class="layout">
      <${Sidebar} active=${page} onNav=${onNav} />
      <main class="content">
        ${err && html`<div class="pane"><p class="err">${err}</p></div>`}
        ${content}
      </main>
    </div>
    <div class="footer">orbix · ${info?.firmware ?? ""} · config is local to your device</div>`;
}

render(html`<${App} />`, document.getElementById("app"));
