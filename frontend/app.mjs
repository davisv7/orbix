import { h, render, Component } from "preact";
import { useState, useEffect } from "preact/hooks";
import htm from "htm/preact";
const html = htm.bind(h);

async function j(path) {
  const r = await fetch(path, { cache: "no-store" });
  if (!r.ok) throw new Error(`${path}: ${r.status}`);
  return r.json();
}

const NAV = [
  { group: "Status", items: [
    { id: "home",    label: "Home" },
    { id: "signal",  label: "Signal" },
    { id: "clients", label: "Clients" },
  ]},
  { group: "Wi-Fi", items: [
    { id: "wifi",    label: "Wireless" },
    { id: "guests",  label: "Guest APs" },
    { id: "display", label: "Display" },
  ]},
  { group: "Network", items: [
    { id: "lan",     label: "LAN / DHCP" },
    { id: "dns",     label: "DNS + adblock" },
    { id: "firewall",label: "Firewall" },
    { id: "wireguard", label: "WireGuard" },
  ]},
  { group: "System", items: [
    { id: "sms",     label: "SMS" },
    { id: "logs",    label: "Logs" },
    { id: "backup",  label: "Backup/restore" },
    { id: "at",      label: "AT console" },
    { id: "upgrade", label: "Firmware" },
  ]},
];

function Topbar({ info, uptime }) {
  return html`
    <div class="topbar">
      <span class="logo">orbix</span>
      <div class="chips">
        <span class="chip">UP<b>${uptime || "—"}</b></span>
        <span class="chip">RSSI<b>—dBm</b></span>
        <span class="chip">CARRIER<b>—</b></span>
        <span class="chip">BATT<b>—%</b></span>
        <span class="chip">VER<b>${info?.firmware?.split(' ').pop() ?? "—"}</b></span>
      </div>
    </div>`;
}

function Subnav({ active, onNav }) {
  return html`
    <div class="subnav">
      ${["Dashboard", "Advanced", "Wi-Fi", "Status", "Admin"].map(l => html`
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
               href="#${it.id}" onClick=${e => { e.preventDefault(); onNav(it.id); }}>
              ${it.label}
            </a>
          `)}
        </div>
      `)}
    </nav>`;
}

function Home({ info, wifi, health }) {
  return html`
    <div class="pane">
      <h1>Dashboard</h1>
      <p>Welcome to <b>orbix</b>. Your old friend <code>goahead</code> has been evicted.</p>
    </div>
    <div class="pane">
      <h2>Device</h2>
      <div class="kv">
        <div class="k">Model</div>      <div class="v">${info?.model}</div>
        <div class="k">Firmware</div>   <div class="v">${info?.firmware}</div>
        <div class="k">Hardware</div>   <div class="v">${info?.hardware}</div>
        <div class="k">Kernel</div>     <div class="v">${info?.kernel}</div>
        <div class="k">Hostname</div>   <div class="v">${info?.hostname}</div>
        <div class="k">Serial</div>     <div class="v">${info?.serialAbbr}</div>
      </div>
    </div>
    <div class="pane">
      <h2>Wi-Fi SSIDs</h2>
      <table class="table">
        <thead><tr><th>Slot</th><th>Name</th><th>SSID</th><th>Enabled</th><th>Security</th></tr></thead>
        <tbody>
          ${(wifi || []).map(w => html`
            <tr>
              <td class="num">${w.slot}</td>
              <td>${w.name}</td>
              <td>${w.ssid || html`<span class="status-off">(unset)</span>`}</td>
              <td>${w.enabled
                ? html`<span class="led led-on"></span><span class="ok">yes</span>`
                : html`<span class="led led-off"></span><span class="status-off">no</span>`}</td>
              <td>${w.security}</td>
            </tr>`)}
        </tbody>
      </table>
    </div>
    <div class="pane">
      <h2>API health</h2>
      <pre style="font: 10px var(--mono); margin: 0; color: var(--ink-mute);">${JSON.stringify(health || {}, null, 2)}</pre>
    </div>`;
}

function Placeholder({ id }) {
  return html`
    <div class="pane">
      <h1>${id}</h1>
      <p>This page is not implemented yet. Coming soon:
        <ul>
          <li>Feature parity with the stock UI's equivalent page</li>
          <li>Linksys-era theming</li>
          <li>Real API bindings against <code>/api/v1/${id}/*</code></li>
        </ul>
      </p>
    </div>`;
}

function App() {
  const [page, setPage] = useState(() => (location.hash || "#home").slice(1));
  const [health, setHealth] = useState(null);
  const [info, setInfo] = useState(null);
  const [wifi, setWifi] = useState(null);
  const [err, setErr] = useState(null);

  useEffect(() => {
    (async () => {
      try {
        const [h, i, w] = await Promise.all([
          j("/api/v1/health"),
          j("/api/v1/device/info"),
          j("/api/v1/wifi/ssids"),
        ]);
        setHealth(h); setInfo(i); setWifi(w);
      } catch (e) { setErr(String(e)); }
    })();
    const t = setInterval(() => j("/api/v1/health").then(setHealth).catch(()=>{}), 10000);
    window.addEventListener("hashchange", () => setPage((location.hash || "#home").slice(1)));
    return () => clearInterval(t);
  }, []);

  return html`
    <${Topbar} info=${info} uptime=${health?.uptime} />
    <${Subnav} />
    <div class="layout">
      <${Sidebar} active=${page} onNav=${(id) => { location.hash = id; setPage(id); }} />
      <main class="content">
        ${err && html`<div class="pane err">${err}</div>`}
        ${page === "home" ? html`<${Home} info=${info} wifi=${wifi} health=${health} />` : html`<${Placeholder} id=${page} />`}
      </main>
    </div>
    <div class="footer">orbix · ${info?.firmware ?? ""} · all config is local to your device</div>`;
}

render(html`<${App} />`, document.getElementById("app"));
