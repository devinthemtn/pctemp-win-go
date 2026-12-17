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
    if (armTimer !== undefined) disarm();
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
}
tick();
setInterval(tick, 1000);

new ResizeObserver(() => {
    draw();
    if (last) renderCores(last.cpu.cores);
}).observe(document.querySelector(".grid")!);

$("mini-bar").onclick = () => void Events.Emit("dash:action", "mini-bar");

Events.On("dash:view", (ev) => render(ev.data as View));
// Ask for the first view now that we're listening.
void Events.Emit("dash:action", "ready");
