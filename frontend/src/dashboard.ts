// Draws the dashboard from the views Go sends once a second. Go decides the
// numbers, text and load colours; this lays them out and draws the graphs.
import {Events} from "@wailsio/runtime";
import "./dashboard.css";

interface Core { load: number; color: string; history: number[] }
interface NetSide {
    rate: number; rateText: string; peakText: string; totalText: string;
    scale: number; scaleText: string; history: number[];
}
interface Proc { pid: number; name: string; cpu: number; mem: number; memPct: number; memText: string }
interface ProcInfo {
    pid: number; name: string; exe: string; cmdline: string; user: string; parent: string;
    threads: number; started: string; uptime: string; killable: boolean; gone: boolean;
}
interface ProcKilled { pid: number; error: string }
interface Sensor { label: string; value: string; color: string }
interface View {
    cpu: { name: string; total: number; totalColor: string; history: number[]; cores: Core[] };
    net: { interface: string; down: NetSide; up: NetSide };
    procs: Proc[];
    sensors: Sensor[] | null;
    lhm: boolean;
}

// As many samples as Go keeps (dash.HistoryLen): the graphs fill from the right.
const HISTORY = 120;
// The mini bar's colours and load thresholds (widget.OK/Warm/Hot, LoadLimits).
const OK = "#6edc8c", WARM = "#f5b946", HOT = "#f55a50";
const css = getComputedStyle(document.documentElement);
const v = (name: string) => css.getPropertyValue(name).trim();
const GRID = v("--grid"), DIM = v("--dim"), DOWN = v("--down"), UP = v("--up");

const $ = <T extends HTMLElement>(id: string) => document.getElementById(id) as T;
let last: View | null = null;

function el(tag: string, cls?: string, text?: string): HTMLElement {
    const e = document.createElement(tag);
    if (cls) e.className = cls;
    if (text !== undefined) e.textContent = text;
    return e;
}

function formatRate(bps: number): string {
    const units = ["B", "KB", "MB", "GB", "TB"];
    let i = 0;
    while (bps >= 1000 && i < units.length - 1) {
        bps /= 1024;
        i++;
    }
    const n = i === 0 ? bps.toFixed(0) : bps < 10 ? bps.toFixed(2) : bps < 100 ? bps.toFixed(1) : bps.toFixed(0);
    return `${n} ${units[i]}/s`;
}

// ---------- canvas ----------

/** Sizes the canvas to its box at the screen's pixel density and clears it. */
function prepare(c: HTMLCanvasElement): [CanvasRenderingContext2D, number, number] {
    const dpr = window.devicePixelRatio || 1;
    const w = c.clientWidth, h = c.clientHeight;
    if (c.width !== Math.round(w * dpr) || c.height !== Math.round(h * dpr)) {
        c.width = Math.round(w * dpr);
        c.height = Math.round(h * dpr);
    }
    const ctx = c.getContext("2d")!;
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    ctx.clearRect(0, 0, w, h);
    return [ctx, w, h];
}

// Room on the left of the big graphs for their axis labels.
const GUTTER = 64;

/** x of sample i of n in a plot w wide, with the newest at the right edge. */
const xAt = (i: number, n: number, w: number) => w - ((n - 1 - i) / (HISTORY - 1)) * w;

/** Fills and outlines a history as an area rising from (or, flipped, hanging from) baseY. */
function area(ctx: CanvasRenderingContext2D, hist: number[], w: number, baseY: number, height: number,
              scale: number, fill: CanvasGradient | string, line: CanvasGradient | string, down = false) {
    const n = hist.length;
    if (n === 0) return;
    const y = (val: number) => baseY + (down ? 1 : -1) * Math.min(val / scale, 1) * height;
    ctx.beginPath();
    ctx.moveTo(xAt(0, n, w), baseY);
    hist.forEach((val, i) => ctx.lineTo(xAt(i, n, w), y(val)));
    ctx.lineTo(xAt(n - 1, n, w), baseY);
    ctx.closePath();
    ctx.fillStyle = fill;
    ctx.fill();
    ctx.beginPath();
    hist.forEach((val, i) => (i ? ctx.lineTo(xAt(i, n, w), y(val)) : ctx.moveTo(xAt(i, n, w), y(val))));
    ctx.lineWidth = 2;
    ctx.lineJoin = "round";
    ctx.strokeStyle = line;
    ctx.stroke();
}

function hline(ctx: CanvasRenderingContext2D, y: number, w: number) {
    ctx.beginPath();
    ctx.moveTo(GUTTER, Math.round(y) + 0.5);
    ctx.lineTo(w, Math.round(y) + 0.5);
    ctx.strokeStyle = GRID;
    ctx.lineWidth = 1;
    ctx.stroke();
}

function axisLabel(ctx: CanvasRenderingContext2D, text: string, x: number, y: number, base: CanvasTextBaseline) {
    ctx.font = "11px Cascadia Mono, Consolas, monospace";
    ctx.fillStyle = DIM;
    ctx.textBaseline = base;
    ctx.fillText(text, x, y);
}

/** Green, then amber at the warm point (75%), red at the hot point (95%), bottom to top. */
function loadGradient(ctx: CanvasRenderingContext2D, top: number, bottom: number, alpha: string): CanvasGradient {
    const g = ctx.createLinearGradient(0, bottom, 0, top);
    g.addColorStop(0, OK + alpha);
    g.addColorStop(0.65, OK + alpha);
    g.addColorStop(0.75, WARM + alpha);
    g.addColorStop(0.95, HOT + alpha);
    g.addColorStop(1, HOT + alpha);
    return g;
}

// ---------- CPU ----------

const PAD_TOP = 8;

function drawCPU(hist: number[]) {
    const c = $<HTMLCanvasElement>("cpu-graph");
    const [ctx, w, h] = prepare(c);
    const top = PAD_TOP, bottom = h - PAD_TOP, height = bottom - top;
    for (const p of [0, 50, 100]) hline(ctx, bottom - (p / 100) * height, w);
    axisLabel(ctx, "100%", 0, top, "middle");
    axisLabel(ctx, "50%", 0, bottom - height / 2, "middle");
    axisLabel(ctx, "0%", 0, bottom, "middle");
    ctx.translate(GUTTER, 0);
    area(ctx, hist, w - GUTTER, bottom, height, 100, loadGradient(ctx, top, bottom, "40"), loadGradient(ctx, top, bottom, ""));
}

let coreEls: { canvas: HTMLCanvasElement; pct: HTMLElement }[] = [];

function renderCores(cores: Core[]) {
    const box = $("cores");
    if (coreEls.length !== cores.length) {
        const rows = cores.map((_, i) => {
            const row = el("div", "core");
            row.append(el("span", "dim", `C${i}`), document.createElement("canvas"), el("span", "pct"));
            return row;
        });
        box.replaceChildren(...rows);
        coreEls = rows.map((row) => ({canvas: row.children[1] as HTMLCanvasElement, pct: row.children[2] as HTMLElement}));
    }
    cores.forEach((core, i) => {
        const {canvas, pct} = coreEls[i];
        pct.textContent = `${core.load.toFixed(0)}%`;
        // A row of thin bars, one per sample, coloured by the current load.
        const [ctx, w, h] = prepare(canvas);
        const n = core.history.length;
        const slot = w / 40;
        ctx.fillStyle = core.color;
        core.history.forEach((val, j) => {
            const bh = Math.max(1, (Math.min(val, 100) / 100) * h);
            ctx.fillRect(w - (n - j) * slot + 0.5, h - bh, Math.max(1, slot - 1), bh);
        });
    });
}

function renderSensors(view: View) {
    const list = $("sensors");
    const items: HTMLElement[] = [];
    if (!view.lhm) {
        const li = el("li", "lhm");
        li.append(el("span", "dim", "LHM: no data — temperatures need LibreHardwareMonitor's web server"));
        const b = el("button", undefined, "Start LHM") as HTMLButtonElement;
        b.type = "button";
        b.onclick = () => void Events.Emit("dash:action", "start-lhm");
        li.append(b);
        items.push(li);
    }
    for (const s of view.sensors ?? []) {
        const li = el("li");
        const val = el("span", "val", s.value);
        val.style.color = s.color;
        li.append(el("span", "dim", s.label), val);
        items.push(li);
    }
    list.replaceChildren(...items);
}

// ---------- network ----------

function drawNet(net: View["net"]) {
    const c = $<HTMLCanvasElement>("net-graph");
    const [ctx, w, h] = prepare(c);
    // One scale for both halves, so a taller area always means more traffic.
    const scale = Math.max(net.down.scale, net.up.scale);
    const mid = h / 2, half = mid - PAD_TOP;
    hline(ctx, mid, w);
    hline(ctx, PAD_TOP, w);
    hline(ctx, h - PAD_TOP, w);
    const label = formatRate(scale);
    axisLabel(ctx, label, 0, PAD_TOP, "middle");
    axisLabel(ctx, "0", 0, mid, "middle");
    axisLabel(ctx, label, 0, h - PAD_TOP, "middle");
    ctx.translate(GUTTER, 0);
    area(ctx, net.down.history, w - GUTTER, mid, half, scale, DOWN + "40", DOWN);
    area(ctx, net.up.history, w - GUTTER, mid, half, scale, UP + "40", UP, true);
}

function renderNet(net: View["net"]) {
    $("net-if").textContent = net.interface;
    for (const [side, d] of [["down", net.down], ["up", net.up]] as const) {
        $(`${side}-rate`).textContent = d.rateText;
        $(`${side}-peak`).textContent = d.peakText;
        $(`${side}-total`).textContent = d.totalText;
    }
    drawNet(net);
}

// ---------- processes ----------

type Key = keyof Pick<Proc, "pid" | "name" | "cpu" | "mem" | "memPct">;
let sortKey: Key = "cpu";
let sortAsc = false;

function renderProcs(procs: Proc[]) {
    $("proc-count").textContent = `top ${procs.length}`;
    const rows = [...procs].sort((a, b) => {
        const x = a[sortKey], y = b[sortKey];
        const c = typeof x === "string" ? x.localeCompare(y as string, undefined, {sensitivity: "base"}) : (x as number) - (y as number);
        return (sortAsc ? c : -c) || a.pid - b.pid;
    });
    $("proc-rows").replaceChildren(...rows.map((p) => {
        const tr = el("tr");
        const cpu = el("td", "num cpu-cell", p.cpu.toFixed(1));
        cpu.style.setProperty("--w", `${Math.min(p.cpu, 100)}%`);
        cpu.style.backgroundImage = `linear-gradient(${p.cpu >= 75 ? WARM : OK}, ${p.cpu >= 75 ? WARM : OK})`;
        tr.append(el("td", "num dim", String(p.pid)), el("td", undefined, p.name), cpu,
            el("td", "num", p.memText), el("td", "num dim", p.memPct.toFixed(1)));
        tr.title = p.name;
        tr.classList.toggle("selected", p.pid === selected);
        tr.onclick = () => select(p.pid === selected ? null : p.pid);
        return tr;
    }));
    document.querySelectorAll<HTMLElement>("th[data-key]").forEach((th) => {
        th.classList.toggle("sorted", th.dataset.key === sortKey);
        th.classList.toggle("asc", th.dataset.key === sortKey && sortAsc);
    });
}

document.querySelectorAll<HTMLElement>("th[data-key]").forEach((th) => {
    th.onclick = () => {
        const key = th.dataset.key as Key;
        if (key === sortKey) sortAsc = !sortAsc;
        else {
            sortKey = key;
            // Names read best A→Z; numbers biggest first.
            sortAsc = key === "name" || key === "pid";
        }
        if (last) renderProcs(last.procs);
    };
});

// ---------- process detail and ending a process ----------

// The process picked in the table, its detail as Go last sent it, and when
// that was asked for.
let selected: number | null = null;
let info: ProcInfo | null = null;
let infoAsked = 0;
// A kill button must be clicked twice: the first click arms it for a few seconds.
let armTimer: number | undefined;
// Processes ended from here, kept out of the table until Go's list drops them.
const ended = new Set<number>();

const detail = $("proc-detail");
const killBtn = $<HTMLButtonElement>("pd-kill");

function askInfo(pid: number) {
    infoAsked = Date.now();
    void Events.Emit("dash:action", `proc-info:${pid}`);
}

function disarm() {
    clearTimeout(armTimer);
    armTimer = undefined;
    killBtn.classList.remove("armed");
    killBtn.textContent = "End process";
}

function status(text: string, err = false) {
    const s = $("pd-status");
    s.textContent = text;
    s.classList.toggle("pd-status-err", err);
}

function select(pid: number | null) {
    selected = pid;
    info = null;
    disarm();
    status("");
    detail.hidden = pid === null;
    if (pid !== null) {
        const p = last?.procs.find((x) => x.pid === pid);
        $("pd-name").textContent = p?.name ?? `pid ${pid}`;
        $("pd-pid").textContent = `pid ${pid}`;
        for (const id of ["pd-exe", "pd-cmd", "pd-user", "pd-parent", "pd-started"]) $(id).textContent = "";
        $("pd-threads").textContent = "--";
        killBtn.disabled = true;
        askInfo(pid);
    }
    if (last) renderProcs(last.procs);
    renderDetailLive();
}

/** The figures that change every view: CPU and memory, from the table's data. */
function renderDetailLive() {
    if (selected === null) return;
    const p = last?.procs.find((x) => x.pid === selected);
    $("pd-cpu").textContent = p ? `${p.cpu.toFixed(1)}%` : "--";
    $("pd-mem").textContent = p ? `${p.memText} (${p.memPct.toFixed(1)}%)` : "--";
    // Keep the detail fresh (uptime, threads) without asking every second.
    if (!ended.has(selected) && Date.now() - infoAsked > 3000) askInfo(selected);
}

function renderInfo(pi: ProcInfo) {
    if (pi.pid !== selected) return;
    info = pi;
    if (pi.name) $("pd-name").textContent = pi.name;
    $("pd-exe").textContent = pi.exe;
    $("pd-cmd").textContent = pi.cmdline;
    $("pd-user").textContent = pi.user;
    $("pd-parent").textContent = pi.parent;
    $("pd-threads").textContent = pi.threads ? String(pi.threads) : "--";
    $("pd-started").textContent = pi.started ? `${pi.started} (${pi.uptime} ago)` : "";
    killBtn.disabled = !pi.killable || pi.gone || ended.has(pi.pid);
    if (pi.gone) status("This process has exited.");
    else if (!pi.killable && !ended.has(pi.pid)) status("PC Temp and system processes can't be ended here.");
}

killBtn.onclick = () => {
    if (selected === null || killBtn.disabled) return;
    if (armTimer === undefined) {
        killBtn.classList.add("armed");
        killBtn.textContent = "Click again to end";
        armTimer = window.setTimeout(disarm, 3000);
        return;
    }
    disarm();
    killBtn.disabled = true;
    status("Ending…");
    void Events.Emit("dash:action", `proc-kill:${selected}`);
};

Events.On("dash:proc-info", (ev) => renderInfo(ev.data as ProcInfo));
Events.On("dash:proc-killed", (ev) => {
    const r = ev.data as ProcKilled;
    if (!r.error) {
        ended.add(r.pid);
        if (last) {
            last.procs = last.procs.filter((p) => p.pid !== r.pid);
            renderProcs(last.procs);
        }
    }
    if (r.pid !== selected) return;
    if (r.error) {
        status(r.error, true);
        killBtn.disabled = !(info?.killable ?? false);
    } else {
        status(`Ended ${info?.name || `pid ${r.pid}`}.`);
        renderDetailLive();
    }
});

$("pd-close").onclick = () => select(null);

// ---------- expanding the process list ----------

const grid = document.querySelector<HTMLElement>(".grid")!;
const expandBtn = $<HTMLButtonElement>("proc-expand");

function expand(on: boolean) {
    grid.classList.toggle("procs-big", on);
    expandBtn.textContent = on ? "Collapse" : "Expand";
    expandBtn.title = on ? "Back to the full dashboard (Esc)" : "Expand the process list (Esc to collapse)";
    if (!on) requestAnimationFrame(draw);
}

expandBtn.onclick = () => expand(!grid.classList.contains("procs-big"));

document.addEventListener("keydown", (e) => {
    if (e.key !== "Escape") return;
    if (!panel.hidden) openSettings(false);
    else if (armTimer !== undefined) disarm();
    else if (selected !== null) select(null);
    else if (grid.classList.contains("procs-big")) expand(false);
});

// ---------- hover: crosshair and tooltip ----------

type TipRow = [color: string, label: string, value: string];

interface Graph {
    canvas: HTMLCanvasElement;
    /** Samples in the history. */
    count: () => number;
    rows: (i: number) => TipRow[];
}

const tip = $("tip");
// The graph under the pointer, how many samples back from the newest, and where the pointer is.
let pointer: { g: Graph; back: number; x: number; y: number } | null = null;

const graphs: Graph[] = [
    {
        canvas: $<HTMLCanvasElement>("cpu-graph"),
        count: () => last?.cpu.history.length ?? 0,
        rows: (i) => [[last!.cpu.totalColor, "CPU", `${last!.cpu.history[i].toFixed(0)}%`]],
    },
    {
        canvas: $<HTMLCanvasElement>("net-graph"),
        count: () => last?.net.down.history.length ?? 0,
        rows: (i) => [
            [DOWN, "Download", formatRate(last!.net.down.history[i] ?? 0)],
            [UP, "Upload", formatRate(last!.net.up.history[i] ?? 0)],
        ],
    },
];

/** Draws the crosshair and fills the tooltip for the sample under the pointer. */
function drawPointer() {
    const n = pointer ? pointer.g.count() : 0;
    const i = n - 1 - (pointer?.back ?? 0);
    if (!pointer || i < 0) {
        tip.hidden = true;
        return;
    }
    const {g, back} = pointer;
    const w = g.canvas.clientWidth - GUTTER, h = g.canvas.clientHeight;
    const ctx = g.canvas.getContext("2d")!;
    const dpr = window.devicePixelRatio || 1;
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    const cx = GUTTER + Math.round(xAt(i, n, w)) + 0.5;
    ctx.beginPath();
    ctx.moveTo(cx, 0);
    ctx.lineTo(cx, h);
    ctx.strokeStyle = DIM;
    ctx.lineWidth = 1;
    ctx.stroke();

    tip.replaceChildren(el("div", "dim", back === 0 ? "now" : `${back}s ago`), ...g.rows(i).map(([color, label, value]) => {
        const d = el("div");
        const dot = el("span", "dot");
        dot.style.background = color;
        d.append(dot, `${label} `, el("b", undefined, value));
        return d;
    }));
    tip.hidden = false;
    tip.style.left = `${Math.min(pointer.x + 14, window.innerWidth - tip.offsetWidth - 4)}px`;
    tip.style.top = `${Math.min(pointer.y + 14, window.innerHeight - tip.offsetHeight - 4)}px`;
}

for (const g of graphs) {
    g.canvas.addEventListener("mousemove", (e) => {
        const r = g.canvas.getBoundingClientRect();
        if (e.clientX < r.left + GUTTER) {
            pointer = null;
        } else {
            const back = Math.round(((r.right - e.clientX) / (r.width - GUTTER)) * (HISTORY - 1));
            pointer = {g, back: Math.max(0, back), x: e.clientX, y: e.clientY};
        }
        draw();
    });
    g.canvas.addEventListener("mouseleave", () => {
        pointer = null;
        draw();
    });
}

// ---------- the whole view ----------

function draw() {
    if (!last) return;
    drawCPU(last.cpu.history);
    drawNet(last.net);
    drawPointer();
}

function render(view: View) {
    // Go may still list a process ended a moment ago; once it doesn't, forget it.
    if (ended.size) {
        const live = new Set(view.procs.map((p) => p.pid));
        ended.forEach((pid) => { if (!live.has(pid)) ended.delete(pid); });
        view.procs = view.procs.filter((p) => !ended.has(p.pid));
    }
    last = view;
    $("cpu-name").textContent = view.cpu.name;
    const total = $("cpu-total");
    total.textContent = `${view.cpu.total.toFixed(0)}%`;
    total.style.color = view.cpu.totalColor;
    drawCPU(view.cpu.history);
    renderSensors(view);
    renderCores(view.cpu.cores);
    renderNet(view.net);
    renderProcs(view.procs);
    renderDetailLive();
    drawPointer();
}

function tick() {
    const d = new Date();
    $("clock").textContent = d.toLocaleTimeString([], {hour: "2-digit", minute: "2-digit", second: "2-digit"});
    renderZoneClocks(d);
}
tick();
setInterval(tick, 1000);

new ResizeObserver(() => {
    draw();
    if (last) renderCores(last.cpu.cores);
}).observe(document.querySelector(".grid")!);

$("mini-bar").onclick = () => void Events.Emit("dash:action", "mini-bar");

// ---------- settings ----------

interface Zone { zone: string; label: string }
interface BarSettings { topmost: boolean; style: number; shown: number; zones: Zone[] }
interface SettingsView extends BarSettings {
    styles: { id: number; name: string; fancy: boolean }[];
    metrics: { bit: number; name: string }[];
    maxLabel: number;
}

let settings: SettingsView | null = null;
const panel = $("settings");
const gear = $<HTMLButtonElement>("settings-open");

/** HH:MM, 24-hour, in the zone, like the mini bar's clocks. */
function zoneTime(zone: string, d: Date): string {
    try {
        return d.toLocaleTimeString("en-GB", {timeZone: zone, hour: "2-digit", minute: "2-digit", hourCycle: "h23"});
    } catch {
        return "--:--";
    }
}

/** The zones' times in the top bar and, if it is open, the settings panel. */
function renderZoneClocks(d = new Date()) {
    const zones = settings?.zones ?? [];
    const box = $("zones");
    if (box.children.length !== zones.length) {
        box.replaceChildren(...zones.map(() => {
            const s = el("span");
            s.append(el("span", "dim"), el("span"));
            return s;
        }));
    }
    zones.forEach((z, i) => {
        const s = box.children[i] as HTMLElement;
        s.title = z.zone;
        s.children[0].textContent = z.label;
        s.children[1].textContent = zoneTime(z.zone, d);
    });
    document.querySelectorAll<HTMLElement>(".zone-time[data-zone]").forEach((e) => {
        e.textContent = zoneTime(e.dataset.zone!, d);
    });
}

function sendSettings(change: (s: BarSettings) => void) {
    if (!settings) return;
    const s: BarSettings = {topmost: settings.topmost, style: settings.style, shown: settings.shown,
        zones: settings.zones.map((z) => ({...z}))};
    change(s);
    // Keep the change here too, so a second change before Go answers (a label
    // edited, then a button clicked) builds on it rather than undoing it.
    Object.assign(settings, s);
    void Events.Emit("dash:settings-set", JSON.stringify(s));
}

// Common zones, used if this WebView can't list them all.
const COMMON_ZONES = [
    "UTC", "America/Anchorage", "America/Los_Angeles", "America/Denver", "America/Phoenix", "America/Chicago",
    "America/New_York", "America/Toronto", "America/Vancouver", "America/Mexico_City", "America/Bogota",
    "America/Lima", "America/Santiago", "America/Sao_Paulo", "America/Argentina/Buenos_Aires", "America/Halifax",
    "Pacific/Honolulu", "Atlantic/Reykjavik", "Europe/London", "Europe/Dublin", "Europe/Lisbon", "Europe/Paris",
    "Europe/Berlin", "Europe/Madrid", "Europe/Rome", "Europe/Amsterdam", "Europe/Stockholm", "Europe/Oslo",
    "Europe/Warsaw", "Europe/Athens", "Europe/Helsinki", "Europe/Istanbul", "Europe/Kyiv", "Europe/Moscow",
    "Africa/Cairo", "Africa/Lagos", "Africa/Johannesburg", "Africa/Nairobi", "Asia/Dubai", "Asia/Karachi",
    "Asia/Kolkata", "Asia/Dhaka", "Asia/Bangkok", "Asia/Jakarta", "Asia/Singapore", "Asia/Hong_Kong",
    "Asia/Shanghai", "Asia/Taipei", "Asia/Manila", "Asia/Seoul", "Asia/Tokyo", "Australia/Perth",
    "Australia/Adelaide", "Australia/Brisbane", "Australia/Sydney", "Australia/Melbourne", "Pacific/Auckland",
];

// Every IANA zone this WebView knows, for the search, with the common ones
// added: some engines list only older names (Asia/Calcutta for Asia/Kolkata).
const zoneNames: string[] = (() => {
    let all: string[] = [];
    try {
        all = (Intl as unknown as { supportedValuesOf(k: string): string[] }).supportedValuesOf("timeZone");
    } catch { /* only the common ones, then */ }
    return Array.from(new Set(COMMON_ZONES.concat(all)));
})();

// Everyday names for zones, so "Pacific" or "IST" finds one.
const ZONE_ALIASES: Record<string, string> = {
    "pacific": "America/Los_Angeles", "pst": "America/Los_Angeles", "pdt": "America/Los_Angeles",
    "mountain": "America/Denver", "mst": "America/Denver", "mdt": "America/Denver",
    "central": "America/Chicago", "cst": "America/Chicago", "cdt": "America/Chicago",
    "eastern": "America/New_York", "est": "America/New_York", "edt": "America/New_York",
    "alaska": "America/Anchorage", "hawaii": "Pacific/Honolulu", "atlantic": "America/Halifax",
    "gmt": "UTC", "zulu": "UTC", "bst": "Europe/London", "uk": "Europe/London",
    "cet": "Europe/Paris", "cest": "Europe/Paris", "eet": "Europe/Athens",
    "ist": "Asia/Kolkata", "india": "Asia/Kolkata", "jst": "Asia/Tokyo", "japan": "Asia/Tokyo",
    "kst": "Asia/Seoul", "korea": "Asia/Seoul", "china": "Asia/Shanghai", "beijing": "Asia/Shanghai",
    "aest": "Australia/Sydney", "awst": "Australia/Perth", "nzst": "Pacific/Auckland",
    "san francisco": "America/Los_Angeles", "seattle": "America/Los_Angeles", "boston": "America/New_York",
    "washington": "America/New_York", "miami": "America/New_York", "dallas": "America/Chicago",
    "houston": "America/Chicago", "salt lake city": "America/Denver", "mumbai": "Asia/Kolkata",
    "delhi": "Asia/Kolkata", "new delhi": "Asia/Kolkata", "osaka": "Asia/Tokyo",
};

/** A zone's name as people read it: Asia/Ho_Chi_Minh is "Asia / Ho Chi Minh". */
const readable = (zone: string) => zone.replace(/_/g, " ").replace(/\//g, " / ");
const norm = (s: string) => s.trim().toLowerCase().replace(/[_/]+/g, " ").replace(/\s+/g, " ");

const allZonesSorted = [...zoneNames].sort((a, b) => a.localeCompare(b));

/** The zones matching the search, best first: aliases, then cities that
 *  start with it, then anything containing it. An empty search gives them all, A to Z. */
function searchZones(text: string, max = Infinity): string[] {
    const q = norm(text);
    if (!q) return allZonesSorted.slice(0, max);
    const scored: [number, string][] = [];
    const seen = new Set<string>();
    const add = (score: number, zone: string) => {
        if (!seen.has(zone)) {
            seen.add(zone);
            scored.push([score, zone]);
        }
    };
    for (const [alias, zone] of Object.entries(ZONE_ALIASES)) {
        if (alias === q) add(0, zone);
        else if (q.length >= 3 && alias.startsWith(q)) add(3, zone);
    }
    for (const zone of zoneNames) {
        const full = norm(zone), city = norm(zone.split("/").pop() ?? zone);
        if (full === q || city === q) add(1, zone);
        else if (city.startsWith(q)) add(2, zone);
        else if (full.includes(q)) add(4, zone);
    }
    return scored.sort((a, b) => a[0] - b[0] || a[1].localeCompare(b[1])).slice(0, max).map(([, z]) => z);
}

/** Go's DefaultZoneLabel: a city's initials (New York: NY), or a one-word city's first three letters. */
function defaultLabel(zone: string, max: number): string {
    const words = (zone.split("/").pop() ?? zone).split(/[_-]/).filter(Boolean);
    const label = words.length > 1 ? words.map((w) => w[0]).join("") : (words[0] ?? "").slice(0, 3);
    return label.toUpperCase().slice(0, max);
}

function zoneStatus(text: string) {
    $("zone-status").textContent = text;
}

function zoneError(text: string) {
    const e = $("zone-error");
    e.textContent = text;
    e.hidden = !text;
}

function renderSettings() {
    const s = settings;
    if (!s) return;
    $<HTMLInputElement>("set-topmost").checked = s.topmost;
    const style = $<HTMLSelectElement>("set-style");
    if (style.options.length !== s.styles.length) {
        // The single-row looks, then the fancy shapes, as in the right-click menu.
        const group = (label: string, fancy: boolean) => {
            const g = document.createElement("optgroup");
            g.label = label;
            g.append(...s.styles.filter((o) => o.fancy === fancy).map((o) => {
                const opt = document.createElement("option");
                opt.value = String(o.id);
                opt.textContent = o.name;
                return opt;
            }));
            return g;
        };
        style.replaceChildren(group("Single row", false), group("Fancy shapes", true));
    }
    style.value = String(s.style);
    $("set-metrics").replaceChildren(...s.metrics.map((m) => {
        const label = el("label", "check");
        const box = document.createElement("input");
        box.type = "checkbox";
        box.checked = (s.shown & m.bit) !== 0;
        box.onchange = () => sendSettings((n) => { n.shown = box.checked ? n.shown | m.bit : n.shown & ~m.bit; });
        label.append(box, el("span", undefined, m.name));
        return label;
    }));
    $("set-maxlabel").textContent = String(s.maxLabel);
    $("zone-count").textContent = `(${s.zones.length})`;
    if (dropdownOpen()) renderZoneResults();

    // Leave the zone list alone while one of its labels is being typed in
    // (but not when one of its buttons was just clicked, which has focus too).
    const list = $("set-zones");
    const focused = document.activeElement;
    if (focused instanceof HTMLInputElement && list.contains(focused)) return;
    const now = new Date();
    list.replaceChildren(...s.zones.map((z, i) => {
        const li = el("li");
        const input = document.createElement("input");
        input.value = z.label;
        input.maxLength = s.maxLabel;
        input.setAttribute("aria-label", `Label for ${z.zone}`);
        input.onchange = () => sendSettings((n) => { n.zones[i].label = input.value; });
        input.onkeydown = (e) => { if (e.key === "Enter") input.blur(); };
        const time = el("span", "zone-time dim", zoneTime(z.zone, now));
        time.dataset.zone = z.zone;
        const tools = el("span", "zone-tools");
        const btn = (text: string, title: string, disabled: boolean, act: (zones: Zone[]) => void) => {
            const b = el("button", undefined, text) as HTMLButtonElement;
            b.type = "button";
            b.title = title;
            b.setAttribute("aria-label", title);
            b.disabled = disabled;
            b.onclick = () => sendSettings((n) => act(n.zones));
            return b;
        };
        tools.append(
            btn("↑", "Move up", i === 0, (zs) => zs.splice(i - 1, 0, ...zs.splice(i, 1))),
            btn("↓", "Move down", i === s.zones.length - 1, (zs) => zs.splice(i + 1, 0, ...zs.splice(i, 1))),
            btn("✕", `Remove ${z.zone}`, false, (zs) => zs.splice(i, 1)),
        );
        const name = el("span", "zone-name", z.zone);
        name.title = z.zone;
        li.append(input, name, time, tools);
        return li;
    }));
}

function openSettings(on: boolean) {
    panel.hidden = !on;
    gear.setAttribute("aria-expanded", String(on));
    if (on) {
        void Events.Emit("dash:action", "settings");
        renderSettings();
        $<HTMLInputElement>("set-topmost").focus();
    } else {
        zoneError("");
        gear.focus();
    }
}

gear.onclick = () => openSettings(panel.hidden);
$("settings-close").onclick = () => openSettings(false);
// A click on the dimmed dashboard, outside the panel, closes it.
panel.addEventListener("mousedown", (e) => { if (e.target === panel) openSettings(false); });
$<HTMLInputElement>("set-topmost").onchange = (e) =>
    sendSettings((n) => { n.topmost = (e.target as HTMLInputElement).checked; });
$<HTMLSelectElement>("set-style").onchange = (e) =>
    sendSettings((n) => { n.style = Number((e.target as HTMLSelectElement).value); });

const zoneInput = $<HTMLInputElement>("zone-input");
const zoneResults = $("zone-results");

function addZone(zone: string) {
    if (!settings) {
        zoneError("The settings haven't loaded yet. Close this panel and open it again.");
        return;
    }
    settings.zones ??= [];
    if (settings.zones.some((z) => z.zone === zone)) {
        zoneError(`${readable(zone)} is already in your list.`);
        return;
    }
    const label = defaultLabel(zone, settings.maxLabel);
    zoneError("");
    zoneStatus(`Added ${readable(zone)} as ${label}. It's on the mini bar now.`);
    zoneInput.value = "";
    closeDropdown();
    sendSettings((n) => n.zones.push({zone, label}));
}

// The dropdown under the search box: every zone at first, fewer as you type.
let matches: string[] = [];
let active = 0;

function dropdownOpen(): boolean {
    return !zoneResults.hidden;
}

function closeDropdown() {
    zoneResults.hidden = true;
    zoneInput.setAttribute("aria-expanded", "false");
}

function openDropdown() {
    zoneResults.hidden = false;
    zoneInput.setAttribute("aria-expanded", "true");
    renderZoneResults();
}

function setActive(i: number) {
    if (matches.length === 0) return;
    active = Math.max(0, Math.min(i, matches.length - 1));
    zoneResults.querySelectorAll(".zone-result").forEach((e, j) => e.classList.toggle("active", j === active));
    zoneResults.children[active]?.scrollIntoView({block: "nearest"});
}

/** Fills the dropdown with the search's matches, each with its time now. */
function renderZoneResults() {
    const q = zoneInput.value;
    matches = searchZones(q);
    const have = new Set((settings?.zones ?? []).map((z) => z.zone));
    // Start on the first zone not already added.
    active = Math.max(0, matches.findIndex((z) => !have.has(z)));
    zoneError(q.trim() && matches.length === 0 ? `No time zone matches "${q.trim()}". Try a city such as Denver or a name such as Pacific.` : "");
    if (!dropdownOpen()) return;
    const now = new Date();
    zoneResults.replaceChildren(...matches.map((zone, i) => {
        const li = el("li", "zone-result");
        li.setAttribute("role", "option");
        const added = have.has(zone);
        li.classList.toggle("added", added);
        li.classList.toggle("active", i === active);
        li.setAttribute("aria-disabled", String(added));
        li.append(el("span", "zone-name", readable(zone)), el("span", "dim", added ? "added" : zoneTime(zone, now)));
        li.title = added ? `${zone} is already in your list` : `Add ${zone}`;
        // mousedown, so the search box keeps focus and the dropdown stays open.
        li.addEventListener("mousedown", (e) => {
            e.preventDefault();
            if (!added) addZone(zone);
        });
        li.addEventListener("mousemove", () => { if (active !== i) setActive(i); });
        return li;
    }));
    if (matches.length === 0) zoneResults.append(el("li", "zone-none dim", "No matches"));
}

zoneInput.addEventListener("focus", openDropdown);
zoneInput.addEventListener("click", () => { if (!dropdownOpen()) openDropdown(); });
zoneInput.addEventListener("blur", closeDropdown);
zoneInput.addEventListener("input", () => {
    zoneStatus("");
    if (!dropdownOpen()) openDropdown();
    else renderZoneResults();
    zoneResults.scrollTop = 0;
});
zoneInput.addEventListener("keydown", (e) => {
    if (e.key === "ArrowDown" || e.key === "ArrowUp") {
        e.preventDefault();
        if (!dropdownOpen()) openDropdown();
        else setActive(active + (e.key === "ArrowDown" ? 1 : -1));
    } else if (e.key === "Escape" && (dropdownOpen() || zoneInput.value)) {
        // Esc closes the dropdown (and clears the search) first; another Esc closes the panel.
        e.stopPropagation();
        if (dropdownOpen()) closeDropdown();
        else zoneInput.value = "";
    }
});
// Enter adds the highlighted zone.
$<HTMLFormElement>("zone-add").onsubmit = (e) => {
    e.preventDefault();
    const zone = matches[active];
    if (zone && !(settings?.zones ?? []).some((z) => z.zone === zone)) addZone(zone);
};

Events.On("dash:settings", (ev) => {
    settings = ev.data as SettingsView;
    settings.zones ??= [];
    renderSettings();
    renderZoneClocks();
});
Events.On("dash:open-settings", () => openSettings(true));

Events.On("dash:view", (ev) => render(ev.data as View));
// Ask for the first view and the settings (for the top bar's time zones) now that we're listening.
void Events.Emit("dash:action", "ready");
void Events.Emit("dash:action", "settings");
