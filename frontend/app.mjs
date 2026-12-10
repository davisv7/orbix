import { h, render } from "preact";
import { useState, useEffect, useCallback } from "preact/hooks";
import htm from "htm/preact";
const html = htm.bind(h);

const AUTH_KEY = "orbix.token";
function getStoredToken() {
  try { return localStorage.getItem(AUTH_KEY) || ""; } catch { return ""; }
}
function setStoredToken(t) {
  try { if (t) localStorage.setItem(AUTH_KEY, t); else localStorage.removeItem(AUTH_KEY); } catch {}
}
// auth gate state (set once at boot, flipped by j() when it sees a 401)
let authNeeded = false;
let authNotify = () => {};
async function j(path, opts) {
  opts = opts || {};
  const headers = { ...(opts.headers || {}) };
  const tok = getStoredToken();
  if (tok) headers["X-Orbix-Token"] = tok;
  const r = await fetch(path, { cache: "no-store", ...opts, headers });
  if (r.status === 401) {
    authNeeded = true; authNotify();
    throw new Error(`${path}: 401 (auth required)`);
  }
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
    { id: "signal",   label: "Signal / Cellular" },
  ]},
  { group: "Wi-Fi",   items: [
    { id: "wifi",     label: "Wireless" },
    { id: "display",  label: "Display + screensaver" },
    { id: "clients",  label: "Connected clients" },
  ]},
  { group: "Network", items: [
    { id: "adblock",  label: "DNS adblock" },
    { id: "firewall", label: "Firewall" },
    { id: "portfwd",  label: "Port forwarding" },
    { id: "wireguard",label: "WireGuard" },
    { id: "wifista",  label: "Wi-Fi client mode" },
  ]},
  { group: "Cellular", items: [
    { id: "apn",      label: "APN profiles" },
  ]},
  { group: "System",  items: [
    { id: "sms",      label: "SMS" },
    { id: "ussd",     label: "USSD dialer" },
    { id: "atcon",    label: "AT console" },
    { id: "logs",     label: "Logs" },
    { id: "schedule", label: "Wi-Fi schedule" },
    { id: "privacy",  label: "Privacy" },
    { id: "tokens",   label: "API tokens" },
    { id: "backup",   label: "Backup/restore" },
    { id: "upgrade",  label: "Firmware" },
    { id: "admin",    label: "System admin" },
  ]},
];

/* ---------- Chrome ---------- */
function Topbar({ info, health, stats }) {
  const batt = stats?.battery;
  const doLogout = async () => {
    if (!confirm("Log out of this orbix session?")) return;
    try { await j("/api/v1/auth/logout", { method: "POST" }); } catch {}
    setStoredToken("");
    location.reload();
  };
  return html`
    <div class="topbar">
      <span class="logo">orbix</span>
      <div class="chips">
        <span class="chip">UP<b>${fmtUptime(stats?.uptimeSec)}</b></span>
        <span class="chip">LOAD<b>${stats?.loadavg?.[0] ?? "—"}</b></span>
        <span class="chip">MEM<b>${stats ? fmtBytes(stats.memTotalKB - stats.memAvailKB) + "/" + fmtBytes(stats.memTotalKB) : "—"}</b></span>
        <span class="chip">BATT<b>${batt ? batt.levelPct + "%" : "—"}</b></span>
        <span class="chip">API<b>${health?.uptime ?? "—"}</b></span>
        ${getStoredToken() ? html`<a class="chip" href="#" onClick=${e => { e.preventDefault(); doLogout(); }}>LOGOUT</a>` : null}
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

const SECURITY_MODES = [
  {v: 0, l: "Open (no password)"},
  {v: 1, l: "WEP"},
  {v: 2, l: "WPA-PSK"},
  {v: 3, l: "WPA2-PSK (AES)"},
  {v: 4, l: "WPA/WPA2-PSK Mixed (legacy)"},
];

function Wifi() {
  const [raw, setRaw] = useState(null);
  const [draft, setDraft] = useState(null);
  const [err, setErr] = useState(null);
  const [saving, setSaving] = useState(false);
  const [msg, setMsg] = useState(null);

  const load = async () => {
    try {
      // GetWirelessInfo with decoded securitykey (plaintext) so we can edit inline.
      const full = await j("/api/v1/wifi/ssids/full");
      setRaw(full);
      setDraft(JSON.parse(JSON.stringify(full.wifiList || [])));
      setErr(null);
    } catch (e) { setErr(String(e)); }
  };
  useEffect(() => { load(); }, []);

  const update = (i, k, v) => {
    const next = draft.slice();
    next[i] = {...next[i], [k]: v};
    setDraft(next);
  };

  const save = async () => {
    if (!confirm("Apply Wi-Fi changes? The network will drop for 5-10s.")) return;
    setSaving(true); setMsg(null);
    try {
      // securitykey values in draft are plaintext (server decoded them on GET);
      // our backend re-encodes them server-side before SetWirelessInfo.
      const r = await j("/api/v1/wifi/ssids/set", {
        method: "POST", headers: {"Content-Type":"application/json"},
        body: JSON.stringify({ wifiList: draft })
      });
      setMsg(r.retcode === 0 ? "Applied." : "retcode " + JSON.stringify(r));
      setTimeout(load, 3000);
    } catch (e) { setMsg("Error: " + e); }
    setSaving(false);
  };

  if (err) return html`<div class="pane"><h1>Wireless</h1><p class="err">${err}</p></div>`;
  if (!draft) return html`<div class="pane"><h1>Wireless</h1><p>Loading...</p></div>`;

  const bandLabel = (s) => s.band === 0 || s.freqband === 0 ? "2.4 GHz" : "5 GHz";
  const slotName = (i) => i < 2 ? (i === 0 ? "Primary 2.4 GHz" : "Primary 5 GHz")
                                 : ("Guest AP " + (i - 1));

  return html`
    <div class="pane">
      <h1>Wireless</h1>
      <p>Four SSID slots. Primary bands + two guest APs (QCMAP-plumbed, hidden in the stock UI).
         Changes apply immediately -- expect a few seconds of disruption.</p>
    </div>
    ${draft.map((s, i) => html`
      <div class="pane">
        <h2>Slot ${i}: ${slotName(i)} (${bandLabel(s)})</h2>
        <div class="field">
          <label><input type="checkbox" checked=${s.ssidstatus === 1} onChange=${e => update(i, "ssidstatus", e.target.checked ? 1 : 0)} /> Enabled</label>
        </div>
        <div class="field"><label>SSID</label>
          <input type="text" value=${s.ssid} onInput=${e => update(i, "ssid", e.target.value)} maxlength="32" /></div>
        <div class="field"><label>Security</label>
          <select value=${s.securitymode} onChange=${e => update(i, "securitymode", parseInt(e.target.value))}>
            ${SECURITY_MODES.map(m => html`<option value=${m.v} selected=${m.v === s.securitymode}>${m.l}</option>`)}
          </select></div>
        <div class="field"><label>Password (shown decoded; edit to change)</label>
          <input type="text" value=${s.securitykey ?? ""} onInput=${e => update(i, "securitykey", e.target.value)} placeholder="8-63 chars" maxlength="63" />
        </div>
        <div class="field">
          <label><input type="checkbox" checked=${s.broadcast === 1} onChange=${e => update(i, "broadcast", e.target.checked ? 1 : 0)} /> Broadcast SSID (visible)</label>
          <label style="margin-left: 16px"><input type="checkbox" checked=${s.apisolate === 1} onChange=${e => update(i, "apisolate", e.target.checked ? 1 : 0)} /> AP isolation (clients can't see each other)</label>
          <label style="margin-left: 16px"><input type="checkbox" checked=${s.wmmenable === 1} onChange=${e => update(i, "wmmenable", e.target.checked ? 1 : 0)} /> WMM (QoS)</label>
        </div>
        <div class="field"><label>Max clients</label>
          <input type="text" value=${s.maxuser} onInput=${e => update(i, "maxuser", parseInt(e.target.value) || 1)} style="width: 60px" /></div>
      </div>
    `)}
    <div class="pane">
      <button class="btn primary" onClick=${save} disabled=${saving}>${saving ? "Saving..." : "Apply all"}</button>
      <button class="btn" onClick=${load} style="margin-left: 8px">Revert / reload</button>
      ${msg && html`<div style="margin-top:8px"><code>${msg}</code></div>`}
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

/* ---------- Signal / Cellular ---------- */
const NET_TYPE  = {0:"unknown", 1:"GSM", 2:"GPRS", 3:"EDGE", 4:"UMTS", 5:"HSDPA", 6:"HSUPA", 7:"HSPA", 8:"LTE", 9:"LTE-A", 10:"5G-NSA", 11:"5G-SA"};
const PIN_STATE = {0:"disabled", 1:"required", 2:"verified", 3:"not-set", 4:"blocked", 5:"perm-blocked"};
const DIAL_STATE = {100001:"idle", 100002:"connected", 100003:"disconnecting", 100004:"disconnected", 100005:"dialing"};

function Signal() {
  const [ci, setCi] = useState(null);
  const [err, setErr] = useState(null);
  const [savingRoam, setSavingRoam] = useState(false);
  const load = useCallback(() => j("/api/v1/cellular/info").then(setCi).catch(e => setErr(String(e))), []);
  useEffect(() => {
    load();
    const t = setInterval(load, 5000);
    return () => clearInterval(t);
  }, [load]);
  const setRoam = async (allowed) => {
    setSavingRoam(true);
    try {
      await j("/api/v1/cellular/data-roaming", {
        method: "POST", headers: {"Content-Type":"application/json"},
        body: JSON.stringify({ allowed }),
      });
      await load();
    } catch (e) { alert("Could not change roaming: " + e); }
    finally { setSavingRoam(false); }
  };
  if (err) return html`<div class="pane"><h1>Signal</h1><p class="err">${err}</p></div>`;
  if (!ci) return html`<div class="pane"><h1>Signal</h1><p>Loading...</p></div>`;
  return html`
    <div class="pane">
      <h1>Signal / Cellular</h1>
      <div class="kv">
        <div class="k">Operator</div>   <div class="v">${ci.operatorName || "(not registered)"}</div>
        <div class="k">Network</div>    <div class="v">${NET_TYPE[ci.networkType] || `type ${ci.networkType}`}</div>
        <div class="k">Signal</div>     <div class="v">${ci.signalLevel} / 5 bars</div>
        <div class="k">Currently roaming</div><div class="v">${ci.roamStatus ? "yes" : "no"}</div>
        <div class="k">Data roaming allowed</div>
        <div class="v">
          <label class="toggle">
            <input type="checkbox" checked=${ci.dataRoamingAllowed} disabled=${savingRoam}
                   onChange=${e => setRoam(e.currentTarget.checked)} />
            <span>${ci.dataRoamingAllowed ? "allowed" : "blocked"}${savingRoam ? " — saving..." : ""}</span>
          </label>
        </div>
        <div class="k">VoLTE</div>      <div class="v">${ci.volteStatus ? "yes" : "no"}</div>
      </div>
    </div>
    <div class="pane">
      <h2>SIM</h2>
      <div class="kv">
        <div class="k">Status</div>     <div class="v">${ci.simStatus === 1 ? "present" : `code ${ci.simStatus}`}</div>
        <div class="k">PIN</div>        <div class="v">${PIN_STATE[ci.pinStatus] || ci.pinStatus}</div>
        <div class="k">PIN tries</div>  <div class="v">${ci.pinTimes}</div>
        <div class="k">PUK tries</div>  <div class="v">${ci.pukTimes}</div>
      </div>
    </div>
    <div class="pane">
      <h2>WAN</h2>
      <div class="kv">
        <div class="k">Dial state</div>  <div class="v">${DIAL_STATE[ci.dialStatus] || ci.dialStatus}</div>
        <div class="k">Internet mode</div><div class="v">${ci.internetMode === 4 ? "mobile LTE" : `code ${ci.internetMode}`}</div>
      </div>
    </div>`;
}

/* ---------- SMS ---------- */
function SMS() {
  const [box, setBox] = useState(null);
  const [to, setTo] = useState("");
  const [text, setText] = useState("");
  const [sendResult, setSendResult] = useState(null);
  useEffect(() => { j("/api/v1/sms/inbox").then(setBox).catch(() => {}); }, []);

  const send = async (e) => {
    e.preventDefault();
    setSendResult("sending...");
    try {
      const r = await j("/api/v1/sms/send", { method: "POST", headers: {"Content-Type":"application/json"}, body: JSON.stringify({ to, text }) });
      setSendResult(r.retcode === 0 ? "sent OK" : `response: ${JSON.stringify(r)}`);
      j("/api/v1/sms/inbox").then(setBox).catch(() => {});
    } catch (e) { setSendResult("error: " + e); }
  };

  return html`
    <div class="pane">
      <h1>SMS</h1>
      <div class="kv">
        <div class="k">Inbox total</div>    <div class="v">${box?.inBoxTotalCount ?? "-"}</div>
        <div class="k">Inbox unread</div>   <div class="v">${box?.inBoxUnreadCount ?? "-"}</div>
        <div class="k">Outbox</div>         <div class="v">${box?.outBoxTotalCount ?? "-"}</div>
        <div class="k">Drafts</div>         <div class="v">${box?.draftBoxTotalCount ?? "-"}</div>
        <div class="k">Local used / max</div> <div class="v">${box?.localUsed ?? "-"} / ${box?.localMax ?? "-"}</div>
        <div class="k">SIM used / max</div>   <div class="v">${box?.simUsed ?? "-"} / ${box?.simMax ?? "-"}</div>
      </div>
    </div>
    <div class="pane">
      <h2>Send message</h2>
      <form onSubmit=${send}>
        <div class="field"><label>Recipient phone number</label>
          <input type="text" value=${to} onInput=${e => setTo(e.target.value)} placeholder="+15551234567" /></div>
        <div class="field"><label>Message text</label>
          <textarea rows="4" value=${text} onInput=${e => setText(e.target.value)} placeholder="up to 160 chars per SMS part"></textarea></div>
        <button class="btn primary" type="submit">Send</button>
        ${sendResult && html`<div style="margin-top:8px"><code>${sendResult}</code></div>`}
      </form>
    </div>`;
}

/* ---------- USSD ---------- */
function USSD() {
  const [code, setCode] = useState("");
  const [response, setResponse] = useState(null);
  const [busy, setBusy] = useState(false);
  const dial = async (e) => {
    e.preventDefault();
    setBusy(true); setResponse(null);
    try {
      const r = await j("/api/v1/ussd/dial", { method:"POST", headers:{"Content-Type":"application/json"}, body: JSON.stringify({ code }) });
      setResponse(r);
    } catch (e) { setResponse({ error: String(e) }); }
    setBusy(false);
  };
  return html`
    <div class="pane">
      <h1>USSD dialer</h1>
      <p>Send carrier codes like <code>*611*2#</code> to check balance, or <code>*#06#</code> for IMEI.
         The firmware has this plumbed but the stock UI doesn't expose it.</p>
      <form onSubmit=${dial}>
        <div class="field"><label>USSD code</label>
          <input type="text" value=${code} onInput=${e => setCode(e.target.value)} placeholder="*611*2#" /></div>
        <button class="btn primary" type="submit" disabled=${busy}>${busy ? "Dialing..." : "Dial"}</button>
      </form>
      ${response && html`
        <h2>Response</h2>
        <pre style="font: 10px var(--mono); margin: 0; background: #f4f6fb; padding: 8px; border: 1px solid var(--rule);">${JSON.stringify(response, null, 2)}</pre>
      `}
    </div>`;
}

/* ---------- System admin (reboot) ---------- */
function Admin() {
  const [busy, setBusy] = useState(false);
  const [result, setResult] = useState(null);
  const reboot = async () => {
    if (!confirm("Reboot the hotspot? Your Wi-Fi will drop for ~60 seconds.")) return;
    setBusy(true);
    try {
      const r = await j("/api/v1/system/reboot", { method: "POST" });
      setResult("Reboot initiated. The device will come back in ~60s. Reconnect to Wi-Fi then.");
    } catch (e) { setResult("Error: " + e); }
    setBusy(false);
  };
  return html`
    <div class="pane">
      <h1>System admin</h1>
      <h2>Reboot</h2>
      <p>Soft reboot the device. Wi-Fi + LTE drop, come back up after ~60s.</p>
      <button class="btn" onClick=${reboot} disabled=${busy}>${busy ? "Rebooting..." : "Reboot now"}</button>
      ${result && html`<div style="margin-top:8px"><code>${result}</code></div>`}
    </div>
    <div class="pane">
      <h2>Advanced</h2>
      <p>Factory reset, firmware upload, config change audit log coming soon.</p>
    </div>`;
}

/* ---------- Generic JSON-dump page: calls an endpoint, pretty-prints ---------- */
function JsonPage({ title, path, note, fetchOnMount, pollMs }) {
  const [data, setData] = useState(null);
  const [err, setErr] = useState(null);
  const [busy, setBusy] = useState(false);
  const load = async (method = "GET") => {
    setBusy(true); setErr(null);
    try {
      const d = await j(path, { method });
      setData(d);
    } catch (e) { setErr(String(e)); }
    setBusy(false);
  };
  useEffect(() => {
    if (fetchOnMount) load("GET");
    if (pollMs) { const t = setInterval(() => load("GET"), pollMs); return () => clearInterval(t); }
  }, []);
  return html`
    <div class="pane">
      <h1>${title}</h1>
      ${note && html`<p>${note}</p>`}
      <button class="btn" onClick=${() => load("GET")} disabled=${busy}>${busy ? "Loading..." : "Refresh"}</button>
      ${err && html`<div style="margin-top:8px"><span class="err">${err}</span></div>`}
      ${data && html`
        <h2>Response</h2>
        <pre style="font: 10px var(--mono); margin: 0; background: #f4f6fb; padding: 8px; border: 1px solid var(--rule); max-height: 500px; overflow:auto">${JSON.stringify(data, null, 2)}</pre>
      `}
    </div>`;
}

function Firewall()     { return html`<${JsonPage} title="Firewall" path="/api/v1/firewall" note="Current firewall configuration. Rules editor coming next." fetchOnMount=${true} />`; }
function PortForward()  { return html`<${JsonPage} title="Port forwarding" path="/api/v1/firewall/portforward" fetchOnMount=${true} />`; }
function APN()          { return html`<${JsonPage} title="APN profiles" path="/api/v1/apn/profiles" note="The firmware supports custom APNs; the stock UI doesn't expose this. Create/edit UI coming." fetchOnMount=${true} />`; }

function WifiStation() {
  const [scan, setScan] = useState(null);
  const [info, setInfo] = useState(null);
  const [busy, setBusy] = useState(false);
  useEffect(() => { j("/api/v1/wifi/station/info").then(setInfo).catch(() => {}); }, []);
  const doScan = async () => {
    setBusy(true);
    try {
      const r = await j("/api/v1/wifi/station/scan", { method:"POST" });
      setScan(r);
    } catch (e) { setScan({ error: String(e) }); }
    setBusy(false);
  };
  return html`
    <div class="pane">
      <h1>Wi-Fi client mode</h1>
      <p>Use someone else's Wi-Fi as the WAN uplink instead of the cellular connection. Hidden in the stock UI.</p>
      <h2>Current station status</h2>
      ${info ? html`<pre style="font: 10px var(--mono); background: #f4f6fb; padding: 8px; border: 1px solid var(--rule);">${JSON.stringify(info, null, 2)}</pre>` : html`<p>Loading...</p>`}
    </div>
    <div class="pane">
      <h2>Scan nearby networks</h2>
      <button class="btn primary" onClick=${doScan} disabled=${busy}>${busy ? "Scanning..." : "Scan"}</button>
      ${scan && html`<pre style="font: 10px var(--mono); margin-top:8px; background: #f4f6fb; padding: 8px; border: 1px solid var(--rule); max-height:400px; overflow:auto">${JSON.stringify(scan, null, 2)}</pre>`}
    </div>`;
}

function Logs() {
  const [files, setFiles] = useState([]);
  const [selected, setSelected] = useState("");
  const [body, setBody] = useState(null);
  const [err, setErr] = useState(null);
  useEffect(() => { j("/api/v1/system/logs").then(setFiles).catch(e => setErr(String(e))); }, []);
  const open = async (p) => {
    setSelected(p); setBody(null); setErr(null);
    try {
      const d = await j(`/api/v1/system/logs?file=${encodeURIComponent(p)}&lines=300`);
      setBody(d);
    } catch (e) { setErr(String(e)); }
  };
  return html`
    <div class="pane">
      <h1>Logs</h1>
      <table class="table" style="margin-bottom:8px">
        <thead><tr><th>Log</th><th>Path</th><th>Size</th><th>Status</th><th></th></tr></thead>
        <tbody>
          ${files.map(f => html`
            <tr>
              <td>${f.name}</td>
              <td><code>${f.path}</code></td>
              <td class="num">${f.exists ? f.size : "-"}</td>
              <td>${f.exists ? html`<span class="ok">exists</span>` : html`<span class="status-off">missing</span>`}</td>
              <td><button class="btn" disabled=${!f.exists} onClick=${() => open(f.path)}>Tail</button></td>
            </tr>`)}
        </tbody>
      </table>
      ${selected && html`
        <h2>${selected}</h2>
        ${err && html`<div class="err">${err}</div>`}
        ${body && html`<pre style="font: 10px var(--mono); background: #0e0d0b; color: #c3c0b5; padding: 8px; border: 1px solid var(--rule); max-height: 480px; overflow:auto">${body.lines.join("\n")}</pre>`}
      `}
    </div>`;
}

/* ---------- Display + screensaver settings ---------- */
function Display() {
  const [data, setData] = useState(null);
  const [cfg, setCfg] = useState(null);
  const [saveMsg, setSaveMsg] = useState("");
  useEffect(() => { j("/api/v1/display").then(d => { setData(d); setCfg(d.config); }).catch(() => {}); }, []);
  if (!cfg) return html`<div class="pane"><h1>Display + screensaver</h1><p>Loading...</p></div>`;
  const set = (k, v) => setCfg({...cfg, [k]: v});
  const toggleArt = (name) => {
    const cur = cfg.pixelArt || data.available;
    const has = cur.includes(name);
    set("pixelArt", has ? cur.filter(n => n !== name) : [...cur, name]);
  };
  const save = async () => {
    try {
      const r = await j("/api/v1/display", { method:"POST", headers:{"Content-Type":"application/json"}, body: JSON.stringify(cfg) });
      setSaveMsg(r.ok ? "Saved. (The idle daemon needs a restart to pick this up -- forthcoming.)" : JSON.stringify(r));
    } catch (e) { setSaveMsg("Error: " + e); }
  };
  const enabledSet = new Set(cfg.pixelArt || data.available);
  return html`
    <div class="pane">
      <h1>Display + screensaver</h1>
      <div class="field">
        <label><input type="checkbox" checked=${cfg.enabled} onChange=${e => set("enabled", e.target.checked)} /> Auto-run screensaver when idle</label>
      </div>
      <div class="field"><label>Idle seconds before screensaver starts</label>
        <input type="text" value=${cfg.idleSeconds} onInput=${e => set("idleSeconds", parseInt(e.target.value) || 0)} /></div>
      <div class="field"><label>Seconds per screen in cycle</label>
        <input type="text" value=${cfg.cycleSeconds} onInput=${e => set("cycleSeconds", parseInt(e.target.value) || 1)} /></div>
      <div class="field"><label>Screens in cycle (comma-separated: spiral, pixelart, qrwifi)</label>
        <input type="text" value=${(cfg.screens || []).join(",")} onInput=${e => set("screens", e.target.value.split(",").map(s => s.trim()).filter(Boolean))} /></div>
      <div class="field">
        <label><input type="checkbox" checked=${cfg.showQrForAllSsids} onChange=${e => set("showQrForAllSsids", e.target.checked)} /> Cycle QR codes through all enabled SSIDs (vs primary only)</label>
      </div>
    </div>
    <div class="pane">
      <h2>Pixel art gallery</h2>
      <table class="table">
        <thead><tr><th>Preview</th><th>File</th><th>Enabled</th></tr></thead>
        <tbody>
          ${(data.available || []).map(n => html`
            <tr>
              <td><img src="/api/v1/display/pixelart/${encodeURIComponent(n)}.png?token=${encodeURIComponent(getStoredToken())}" alt="${n}" style="width:64px;height:64px;image-rendering:pixelated;background:#eee" onError=${e => e.target.style.display='none'} /></td>
              <td><code>${n}</code></td>
              <td><input type="checkbox" checked=${enabledSet.has(n)} onChange=${() => toggleArt(n)} /></td>
            </tr>`)}
        </tbody>
      </table>
      <p style="font-size:10px;color:var(--ink-mute)">Thumbs are transcoded server-side from the display's native 16-bit RGB565 to PNG so the browser can render them inline.</p>
    </div>
    <div class="pane">
      <button class="btn primary" onClick=${save}>Save display settings</button>
      ${saveMsg && html`<div style="margin-top:8px"><code>${saveMsg}</code></div>`}
    </div>`;
}

/* ---------- AT console ---------- */
function ATConsole() {
  const [cmd, setCmd] = useState("AT");
  const [history, setHistory] = useState([]);
  const send = async (e) => {
    e.preventDefault();
    try {
      const r = await j("/api/v1/at/exec", { method:"POST", headers:{"Content-Type":"application/json"}, body: JSON.stringify({ command: cmd }) });
      setHistory(h => [r, ...h].slice(0, 30));
    } catch (e) { setHistory(h => [{command: cmd, error: String(e)}, ...h].slice(0, 30)); }
  };
  const cheat = [
    ["AT",             "modem ping"],
    ["AT+CGMM",        "model id"],
    ["AT+CGSN",        "IMEI"],
    ["AT+CSQ",         "signal quality"],
    ["AT+COPS?",       "current operator"],
    ["AT+CGREG?",      "LTE registration"],
    ["AT+CGACT?",      "PDP contexts"],
  ];
  return html`
    <div class="pane">
      <h1>AT command console</h1>
      <p>Direct modem AT access. Pipes over <code>/dev/smd7</code> (override via <code>ORBIX_AT_DEVICE</code>).
      Response capture is best-effort for the first cut; refined once we see real output shapes.</p>
      <form onSubmit=${send}>
        <div class="field"><label>Command</label>
          <input type="text" value=${cmd} onInput=${e => setCmd(e.target.value)} style="width:400px" /></div>
        <button class="btn primary" type="submit">Send</button>
        <span style="margin-left:12px;font-size:10px;color:var(--ink-mute)">Quick commands:
          ${cheat.map(([c, n]) => html`<a href="#" onClick=${e => { e.preventDefault(); setCmd(c); }} style="margin-left:6px"><code>${c}</code></a>`)}
        </span>
      </form>
    </div>
    ${history.map(r => html`
      <div class="pane">
        <div style="font-family: var(--mono); color: var(--navy);"><b>&gt;</b> ${r.command} <span style="float:right;font-size:10px;color:var(--ink-mute)">${r.elapsed || ""}</span></div>
        ${r.error
          ? html`<div class="err">${r.error}</div>`
          : html`<pre style="font: 10px var(--mono); margin: 4px 0 0 0; background: #0e0d0b; color: #c3c0b5; padding: 8px; border: 1px solid var(--rule); white-space:pre-wrap">${r.response || "(empty response)"}</pre>`}
      </div>
    `)}`;
}

/* ---------- Connected clients ---------- */
function Clients() {
  const [rows, setRows] = useState([]);
  const [editing, setEditing] = useState(null);
  const [draft, setDraft] = useState({label:"", note:"", blocked:false});
  const load = () => j("/api/v1/clients").then(setRows).catch(() => {});
  useEffect(() => { load(); const t = setInterval(load, 10000); return () => clearInterval(t); }, []);
  const startEdit = (row) => { setEditing(row.mac); setDraft({label: row.label, note: row.note, blocked: row.blocked}); };
  const save = async () => {
    try {
      await j("/api/v1/clients", { method:"POST", headers:{"Content-Type":"application/json"}, body: JSON.stringify({ mac: editing, ...draft }) });
      setEditing(null); load();
    } catch (e) { alert("Save failed: " + e); }
  };
  return html`
    <div class="pane">
      <h1>Connected clients</h1>
      <p>Devices currently on the LAN (from kernel ARP for bridge0). Add labels + notes;
         block toggle is a flag we'll wire to iptables in the next pass.</p>
      <table class="table">
        <thead><tr><th>Label</th><th>IP</th><th>MAC</th><th>Note</th><th>Blocked</th><th></th></tr></thead>
        <tbody>
          ${rows.map(r => html`
            <tr>
              <td>${r.label || html`<span class="status-off">(unnamed)</span>`}</td>
              <td class="num">${r.ip}</td>
              <td class="num">${r.mac}</td>
              <td>${r.note || ""}</td>
              <td>${r.blocked ? html`<span class="err">yes</span>` : html`<span class="status-off">no</span>`}</td>
              <td><button class="btn" onClick=${() => startEdit(r)}>Edit</button></td>
            </tr>`)}
        </tbody>
      </table>
    </div>
    ${editing && html`
      <div class="pane">
        <h2>Edit ${editing}</h2>
        <div class="field"><label>Label</label><input type="text" value=${draft.label} onInput=${e => setDraft({...draft, label: e.target.value})} /></div>
        <div class="field"><label>Note</label><input type="text" value=${draft.note} onInput=${e => setDraft({...draft, note: e.target.value})} style="width:400px" /></div>
        <div class="field"><label><input type="checkbox" checked=${draft.blocked} onChange=${e => setDraft({...draft, blocked: e.target.checked})} /> Block this device</label></div>
        <button class="btn primary" onClick=${save}>Save</button>
        <button class="btn" onClick=${() => setEditing(null)} style="margin-left:8px">Cancel</button>
      </div>
    `}`;
}

/* ---------- API tokens ---------- */
function Tokens() {
  const [rows, setRows] = useState([]);
  const [name, setName] = useState("");
  const [newTok, setNewTok] = useState(null);
  const load = () => j("/api/v1/tokens").then(r => setRows(r || [])).catch(() => {});
  useEffect(load, []);
  const create = async (e) => {
    e.preventDefault();
    try {
      const r = await j("/api/v1/tokens", { method:"POST", headers:{"Content-Type":"application/json"}, body: JSON.stringify({ name }) });
      setNewTok(r); setName(""); load();
    } catch (e) { alert("Error: " + e); }
  };
  const revoke = async (shortTok) => {
    const id = shortTok.split("...")[0];
    if (!confirm(`Revoke token ${shortTok}?`)) return;
    try {
      await j("/api/v1/tokens/" + encodeURIComponent(id), { method:"DELETE" });
      load();
    } catch (e) { alert("Revoke failed: " + e); }
  };
  return html`
    <div class="pane">
      <h1>API tokens</h1>
      <p>Bearer tokens for scripted access to <code>/api/v1/*</code>. Auth is
         enforced once at least one token exists; delete <code>/data/hacks/etc/tokens.json</code>
         on the device to drop back into bootstrap mode if you get locked out.</p>
      <div class="field"><label>Active token (this browser)</label>
        <input type="password" value=${getStoredToken()}
               onInput=${e => setStoredToken(e.currentTarget.value.trim())}
               placeholder="orbix_… (paste one from below to sign this browser in)"
               style="font-family:monospace;" /></div>
      <h2>Existing</h2>
      ${rows.length === 0 ? html`<p class="status-off">No tokens yet.</p>` : html`
        <table class="table">
          <thead><tr><th>Name</th><th>Token (prefix...suffix)</th><th>Created</th><th></th></tr></thead>
          <tbody>
            ${rows.map(t => html`<tr>
              <td>${t.name || "(unnamed)"}</td>
              <td class="num">${t.token}</td>
              <td class="num">${t.created}</td>
              <td><button class="btn" onClick=${() => revoke(t.token)}>Revoke</button></td>
            </tr>`)}
          </tbody>
        </table>
      `}
    </div>
    <div class="pane">
      <h2>Create token</h2>
      <form onSubmit=${create}>
        <div class="field"><label>Name</label>
          <input type="text" value=${name} onInput=${e => setName(e.target.value)} placeholder="my-script" /></div>
        <button class="btn primary" type="submit">Create</button>
      </form>
      ${newTok && html`
        <h2 style="margin-top:12px">Your new token</h2>
        <div class="err">Save this now; it will not be shown again.</div>
        <pre style="font: 11px var(--mono); background: #f4f6fb; padding: 10px; border: 1px solid var(--rule); user-select:all">${newTok.token}</pre>
        <p>Use: <code>Authorization: Bearer ${newTok.token}</code></p>
        <button class="btn primary" onClick=${() => { setStoredToken(newTok.token); alert("Saved as the active token for this browser."); }}>
          Use this token in this browser
        </button>
      `}
    </div>`;
}

/* ---------- Wi-Fi schedule ---------- */
const DAYS = ["Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"];
function Schedule() {
  const [sched, setSched] = useState({ enabled: false, windows: [] });
  const [saveMsg, setSaveMsg] = useState("");
  const [now, setNow] = useState("");
  useEffect(() => {
    j("/api/v1/wifi/schedule").then(d => { setSched(d.schedule || {enabled:false, windows:[]}); setNow(`${d.now} (${d.weekday})`); }).catch(() => {});
  }, []);
  const toggleDay = (i, d) => {
    const win = {...sched.windows[i]};
    win.days = (win.days || []).includes(d) ? win.days.filter(x => x !== d) : [...(win.days || []), d];
    const windows = [...sched.windows]; windows[i] = win;
    setSched({...sched, windows});
  };
  const setWinField = (i, k, v) => {
    const win = {...sched.windows[i], [k]: v};
    const windows = [...sched.windows]; windows[i] = win;
    setSched({...sched, windows});
  };
  const addWin = () => setSched({...sched, windows:[...sched.windows, {days:["Mon","Tue","Wed","Thu","Fri"], from:"07:00", to:"22:00", enable:true}]});
  const rmWin = (i) => setSched({...sched, windows: sched.windows.filter((_,j) => j !== i)});
  const save = async () => {
    try {
      await j("/api/v1/wifi/schedule", { method:"POST", headers:{"Content-Type":"application/json"}, body: JSON.stringify(sched) });
      setSaveMsg("Saved. (Evaluator daemon that flips Wi-Fi is forthcoming.)");
    } catch (e) { setSaveMsg("Error: " + e); }
  };
  return html`
    <div class="pane">
      <h1>Wi-Fi schedule</h1>
      <p>Windows of time when Wi-Fi is on or off. Device clock now: <code>${now}</code>.</p>
      <div class="field">
        <label><input type="checkbox" checked=${sched.enabled} onChange=${e => setSched({...sched, enabled: e.target.checked})} /> Enable scheduling</label>
      </div>
      ${sched.windows.map((w, i) => html`
        <div class="pane" style="padding: 8px; margin-bottom: 8px">
          <div style="display:flex; gap:8px; align-items:center; flex-wrap:wrap">
            <span><b>Window ${i+1}</b></span>
            ${DAYS.map(d => html`
              <label style="margin-left:4px"><input type="checkbox" checked=${(w.days||[]).includes(d)} onChange=${() => toggleDay(i, d)} /> ${d}</label>
            `)}
            <span>From <input type="text" value=${w.from} style="width:60px" onInput=${e => setWinField(i, "from", e.target.value)} /></span>
            <span>To <input type="text" value=${w.to} style="width:60px" onInput=${e => setWinField(i, "to", e.target.value)} /></span>
            <label><input type="checkbox" checked=${w.enable} onChange=${e => setWinField(i, "enable", e.target.checked)} /> Wi-Fi ON during window</label>
            <button class="btn" onClick=${() => rmWin(i)}>Remove</button>
          </div>
        </div>
      `)}
      <button class="btn" onClick=${addWin}>Add window</button>
      <button class="btn primary" onClick=${save} style="margin-left:8px">Save schedule</button>
      ${saveMsg && html`<div style="margin-top:8px"><code>${saveMsg}</code></div>`}
    </div>`;
}

/* ---------- Privacy toggles ---------- */
function Privacy() {
  const [data, setData] = useState(null);
  const [cwmp, setCWMP] = useState("");
  const [oma, setOma] = useState("");
  const [result, setResult] = useState(null);
  useEffect(() => { j("/api/v1/privacy/carrier-mgmt").then(d => { setData(d); setCWMP(d?.cwmp?.url || ""); setOma(d?.omadm?.ip || ""); }).catch(() => {}); }, []);
  const apply = async () => {
    try {
      const r = await j("/api/v1/privacy/carrier-mgmt", { method:"POST", headers:{"Content-Type":"application/json"}, body: JSON.stringify({ cwmpServer: cwmp, omadmServer: oma }) });
      setResult(r);
    } catch (e) { setResult({ error: String(e) }); }
  };
  return html`
    <div class="pane">
      <h1>Privacy / carrier remote management</h1>
      <p>Two channels the carrier can use to remotely re-configure your device:
        <b>CWMP / TR-069</b> and <b>OMA-DM</b>. Clear them to disable.</p>
      <div class="field"><label>CWMP / TR-069 server URL</label>
        <input type="text" value=${cwmp} onInput=${e => setCWMP(e.target.value)} style="width:480px" placeholder="(empty = disabled)" /></div>
      <div class="field"><label>OMA-DM server IP</label>
        <input type="text" value=${oma} onInput=${e => setOma(e.target.value)} style="width:480px" placeholder="(empty = disabled)" /></div>
      <button class="btn primary" onClick=${apply}>Apply</button>
      ${data && html`
        <h2>Current (raw)</h2>
        <pre style="font: 10px var(--mono); background: #f4f6fb; padding: 8px; border: 1px solid var(--rule);">${JSON.stringify(data, null, 2)}</pre>
      `}
      ${result && html`
        <h2>Result</h2>
        <pre style="font: 10px var(--mono); background: #f4f6fb; padding: 8px; border: 1px solid var(--rule);">${JSON.stringify(result, null, 2)}</pre>
      `}
    </div>`;
}

/* ---------- WireGuard ---------- */
function fmtBytes2(n) {
  if (!n) return "0";
  if (n < 1024) return n + " B";
  if (n < 1048576) return (n/1024).toFixed(1) + " KB";
  if (n < 1073741824) return (n/1048576).toFixed(1) + " MB";
  return (n/1073741824).toFixed(2) + " GB";
}
function fmtHandshake(t) {
  if (!t) return "never";
  const now = Math.floor(Date.now()/1000);
  const ago = now - t;
  if (ago < 60) return ago + "s ago";
  if (ago < 3600) return Math.floor(ago/60) + "m ago";
  if (ago < 86400) return Math.floor(ago/3600) + "h ago";
  return Math.floor(ago/86400) + "d ago";
}

function Wireguard() {
  const [status, setStatus] = useState(null);
  const [err, setErr] = useState(null);
  const [adding, setAdding] = useState(false);
  const [newPeer, setNewPeer] = useState({ publicKey:"", endpoint:"", allowedIPs:"", persistentKeepalive:0 });
  const [genkey, setGenkey] = useState(null);

  const load = async () => {
    try { setStatus(await j("/api/v1/wireguard")); setErr(null); }
    catch (e) { setErr(String(e)); }
  };
  useEffect(() => { load(); const t = setInterval(load, 5000); return () => clearInterval(t); }, []);

  const addPeer = async (e) => {
    e.preventDefault();
    try {
      await j("/api/v1/wireguard/peers", {
        method:"POST", headers:{"Content-Type":"application/json"},
        body: JSON.stringify({ peer: {
          publicKey: newPeer.publicKey,
          endpoint: newPeer.endpoint || undefined,
          allowedIPs: newPeer.allowedIPs.split(",").map(s=>s.trim()).filter(Boolean),
          persistentKeepalive: parseInt(newPeer.persistentKeepalive) || 0,
        }})
      });
      setAdding(false);
      setNewPeer({ publicKey:"", endpoint:"", allowedIPs:"", persistentKeepalive:0 });
      load();
    } catch(e) { alert("Add failed: " + e); }
  };

  const removePeer = async (pub) => {
    if (!confirm("Remove peer " + pub.slice(0,16) + "..?")) return;
    try { await j("/api/v1/wireguard/peers/" + encodeURIComponent(pub), { method:"DELETE" }); load(); }
    catch(e) { alert("Remove failed: " + e); }
  };

  const doGenkey = async () => {
    try { setGenkey(await j("/api/v1/wireguard/genkey", { method:"POST" })); }
    catch(e) { alert("genkey failed: " + e); }
  };

  const cycleIf = async (op) => {
    try { await j("/api/v1/wireguard/" + op, { method:"POST" }); load(); }
    catch(e) { alert(op + " failed: " + e); }
  };

  if (err) return html`<div class="pane"><h1>WireGuard</h1><p class="err">${err}</p></div>`;
  if (!status) return html`<div class="pane"><h1>WireGuard</h1><p>Loading...</p></div>`;

  return html`
    <div class="pane">
      <h1>WireGuard</h1>
      <p>In-kernel WireGuard on the RC400L. Modules: <code>udp_tunnel.ko</code>,
         <code>ip6_udp_tunnel.ko</code>, <code>wireguard.ko</code> built from Qualcomm's
         msm-3.18 tree.</p>
      <div class="kv">
        <div class="k">Interface</div>  <div class="v">${status.interface}</div>
        <div class="k">Status</div>
          <div class="v">${status.running
            ? html`<span class="led led-on"></span><span class="ok">up</span>`
            : html`<span class="led led-off"></span><span class="status-off">down</span>`}</div>
        <div class="k">Address</div>    <div class="v">${status.address || "(none)"}</div>
        <div class="k">Listen port</div><div class="v">${status.listenPort || "—"}</div>
        <div class="k">Public key</div> <div class="v" style="word-break:break-all">${status.publicKey || "(none)"}</div>
      </div>
      <div style="margin-top:10px">
        <button class="btn" onClick=${() => cycleIf("up")}>wg-reload (re-apply conf)</button>
        <button class="btn" onClick=${() => cycleIf("down")} style="margin-left:6px">Tear down</button>
      </div>
    </div>

    <div class="pane">
      <h2>Peers (${status.peers.length})</h2>
      ${status.peers.length === 0 ? html`<p class="status-off">No peers configured.</p>` : html`
        <table class="table">
          <thead><tr><th>Public key</th><th>Endpoint</th><th>Allowed IPs</th><th>Handshake</th><th class="num">RX</th><th class="num">TX</th><th>Keepalive</th><th></th></tr></thead>
          <tbody>
            ${status.peers.map(p => html`<tr>
              <td style="word-break:break-all;max-width:220px"><code>${p.publicKey.slice(0, 20)}…${p.publicKey.slice(-4)}</code></td>
              <td class="num">${p.endpoint || "—"}</td>
              <td>${(p.allowedIPs || []).join(", ") || "—"}</td>
              <td>${fmtHandshake(p.latestHandshake)}</td>
              <td class="num">${fmtBytes2(p.rxBytes)}</td>
              <td class="num">${fmtBytes2(p.txBytes)}</td>
              <td class="num">${p.persistentKeepalive ? p.persistentKeepalive + "s" : "—"}</td>
              <td><button class="btn" onClick=${() => removePeer(p.publicKey)}>Remove</button></td>
            </tr>`)}
          </tbody>
        </table>
      `}
      <div style="margin-top:8px">
        ${adding
          ? html`<button class="btn" onClick=${() => setAdding(false)}>Cancel</button>`
          : html`<button class="btn primary" onClick=${() => setAdding(true)}>Add peer</button>`}
        ${!adding && html`<button class="btn" onClick=${doGenkey} style="margin-left:6px">Generate keypair (for a new client)</button>`}
      </div>
      ${genkey && html`
        <h3>New keypair (save these; the private key is not stored)</h3>
        <div class="kv">
          <div class="k">Private</div><div class="v" style="word-break:break-all;user-select:all">${genkey.privateKey}</div>
          <div class="k">Public</div> <div class="v" style="word-break:break-all;user-select:all">${genkey.publicKey}</div>
        </div>
      `}
      ${adding && html`
        <h3 style="margin-top:10px">New peer</h3>
        <form onSubmit=${addPeer}>
          <div class="field"><label>Public key</label>
            <input type="text" value=${newPeer.publicKey} onInput=${e => setNewPeer({...newPeer, publicKey: e.target.value})} style="width:380px" /></div>
          <div class="field"><label>Endpoint (ip:port, optional for roadwarrior)</label>
            <input type="text" value=${newPeer.endpoint} onInput=${e => setNewPeer({...newPeer, endpoint: e.target.value})} placeholder="203.0.113.5:51820" /></div>
          <div class="field"><label>Allowed IPs (comma-separated CIDRs)</label>
            <input type="text" value=${newPeer.allowedIPs} onInput=${e => setNewPeer({...newPeer, allowedIPs: e.target.value})} placeholder="10.44.0.2/32" /></div>
          <div class="field"><label>Persistent keepalive (seconds, 0 = off)</label>
            <input type="text" value=${newPeer.persistentKeepalive} onInput=${e => setNewPeer({...newPeer, persistentKeepalive: e.target.value})} /></div>
          <button class="btn primary" type="submit">Add</button>
        </form>
      `}
    </div>`;
}

/* ---------- Router ---------- */
function AuthBanner({ onSaved }) {
  const [v, setV] = useState("");
  return html`
    <div class="pane auth-banner">
      <h2>API token required</h2>
      <p>This orbix has at least one token configured. Paste one to continue.
         If you've lost all tokens, SSH into the box and
         <code>rm /data/hacks/etc/tokens.json</code> to drop back into bootstrap mode.</p>
      <div class="row">
        <input type="password" placeholder="orbix_…" value=${v}
               onInput=${e => setV(e.currentTarget.value)}
               style="flex:1; font-family:monospace;" />
        <button class="btn-primary" disabled=${!v.trim()}
                onClick=${() => { setStoredToken(v.trim()); onSaved(); }}>
          Save and retry
        </button>
      </div>
    </div>`;
}

function App() {
  const [page, setPage] = useState(() => (location.hash || "#home").slice(1) || "home");
  const [health, setHealth] = useState(null);
  const [info, setInfo] = useState(null);
  const [stats, setStats] = useState(null);
  const [wifi, setWifi] = useState(null);
  const [err, setErr] = useState(null);
  const [needsAuth, setNeedsAuth] = useState(authNeeded);

  // Register the auth-needed callback once; j() flips authNeeded on any 401.
  useEffect(() => { authNotify = () => setNeedsAuth(true); return () => { authNotify = () => {}; }; }, []);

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
    case "signal":  content = html`<${Signal} />`; break;
    case "sms":     content = html`<${SMS} />`; break;
    case "ussd":    content = html`<${USSD} />`; break;
    case "admin":   content = html`<${Admin} />`; break;
    case "firewall":content = html`<${Firewall} />`; break;
    case "portfwd": content = html`<${PortForward} />`; break;
    case "apn":     content = html`<${APN} />`; break;
    case "wifista": content = html`<${WifiStation} />`; break;
    case "wireguard": content = html`<${Wireguard} />`; break;
    case "logs":    content = html`<${Logs} />`; break;
    case "display": content = html`<${Display} />`; break;
    case "atcon":   content = html`<${ATConsole} />`; break;
    case "clients": content = html`<${Clients} />`; break;
    case "tokens":  content = html`<${Tokens} />`; break;
    case "schedule":content = html`<${Schedule} />`; break;
    case "privacy": content = html`<${Privacy} />`; break;
    default:        content = html`<${Placeholder} id=${page} />`;
  }

  return html`
    <${Topbar} info=${info} health=${health} stats=${stats} />
    <${Subnav} />
    <div class="layout">
      <${Sidebar} active=${page} onNav=${onNav} />
      <main class="content">
        ${needsAuth && html`<${AuthBanner} onSaved=${() => { authNeeded = false; setNeedsAuth(false); location.reload(); }} />`}
        ${err && html`<div class="pane"><p class="err">${err}</p></div>`}
        ${content}
      </main>
    </div>
    <div class="footer">orbix · ${info?.firmware ?? ""} · config is local to your device</div>`;
}

render(html`<${App} />`, document.getElementById("app"));
