// Draws the view the Go side sends: it decides what to show, how big the
// window is and which colours to use; this only lays it out.
import {Events} from "@wailsio/runtime";
import "./style.css";

type Box = { L: number; T: number; R: number; B: number };

interface Cell {
    label: string;
    value: string;
    color: string;
    span: number;
    lhm: boolean;
}

interface Shape {
    path: string;
    viewBox: [number, number, number, number];
    width: number;
    height: number;
    gap: number;
    label: Box;
    value: Box;
}

interface View {
    style: "row" | "rounded" | "edged" | "shape";
    cells: Cell[];
    shape?: Shape;
    // The edged row's ends and how far they reach past it, in pixels.
    edge?: "arrows" | "chevron" | "slants" | "tab";
    cap?: number;
}

const ROW_COL = 70;
const ROW_GAP = 8;
const SVG = "http://www.w3.org/2000/svg";

const root = document.getElementById("widget")!;

function el(tag: string, cls: string, text?: string): HTMLElement {
    const e = document.createElement(tag);
    e.className = cls;
    if (text !== undefined) e.textContent = text;
    return e;
}

function renderRow(cells: Cell[]): Node[] {
    return cells.map((c) => {
        const col = el("div", c.lhm ? "col lhm" : "col");
        col.style.width = `${c.span * ROW_COL + (c.span - 1) * ROW_GAP}px`;
        if (c.lhm) {
            col.append(el("span", "label", "LHM: no data"));
            return col;
        }
        const value = el("span", "value", c.value);
        value.style.color = c.color;
        col.append(el("span", "label", c.label), value);
        return col;
    });
}

function band(cls: string, b: Box, text: string): HTMLElement {
    const e = el("div", `band ${cls}`, text);
    Object.assign(e.style, {
        left: `${b.L}%`,
        top: `${b.T}%`,
        width: `${b.R - b.L}%`,
        height: `${b.B - b.T}%`,
    });
    return e;
}

function renderShapes(cells: Cell[], s: Shape): Node[] {
    return cells.map((c, i) => {
        const cell = el("div", "cell");
        cell.style.width = `${s.width}px`;
        cell.style.height = `${s.height}px`;

        // The outline is stretched to the cell like the Rust version's mapping.
        const svg = document.createElementNS(SVG, "svg");
        svg.setAttribute("viewBox", s.viewBox.join(" "));
        svg.setAttribute("preserveAspectRatio", "none");
        const clip = document.createElementNS(SVG, "clipPath");
        clip.id = `clip${i}`;
        const clipPath = document.createElementNS(SVG, "path");
        clipPath.setAttribute("d", s.path);
        clip.append(clipPath);
        const path = document.createElementNS(SVG, "path");
        path.setAttribute("d", s.path);
        path.setAttribute("clip-path", `url(#clip${i})`);
        svg.append(clip, path);

        const value = band("value", s.value, c.value);
        value.style.color = c.color;
        cell.append(svg, band("label", s.label, c.label), value);
        return cell;
    });
}

// ---------- the single row with shaped ends ----------

/** The outline's corners for a w by h row whose ends reach c past its columns. */
function edgePoints(edge: View["edge"], w: number, h: number, c: number): [number, number][] {
    const m = h / 2;
    switch (edge) {
        case "arrows": return [[c, 0], [w - c, 0], [w, m], [w - c, h], [c, h], [0, m]];
        case "chevron": return [[0, 0], [w - c, 0], [w, m], [w - c, h], [0, h], [c, m]];
        case "slants": return [[c, 0], [w, 0], [w - c, h], [0, h]];
        default: return [[0, 0], [w, 0], [w - c, h], [c, h]]; // tab
    }
}

let edged: { edge: View["edge"]; cap: number } | null = null;

/** Draws the edged row's outline to fit the window (again when it resizes). */
function drawEdge() {
    const svg = root.querySelector<SVGSVGElement>(":scope > svg.edge");
    if (!edged || !svg) return;
    const w = root.clientWidth, h = root.clientHeight;
    // Inset half the 1px stroke so it isn't cut off at the window's edge.
    const s = 0.5, sx = (w - 1) / w, sy = (h - 1) / h;
    const pts = edgePoints(edged.edge, w, h, edged.cap).map(([x, y]) => `${(x * sx + s).toFixed(2)},${(y * sy + s).toFixed(2)}`);
    svg.setAttribute("viewBox", `0 0 ${w} ${h}`);
    svg.querySelector("polygon")!.setAttribute("points", pts.join(" "));
}

function edgeOutline(): SVGSVGElement {
    const svg = document.createElementNS(SVG, "svg");
    svg.classList.add("edge");
    svg.append(document.createElementNS(SVG, "polygon"));
    return svg;
}

new ResizeObserver(drawEdge).observe(root);

function render(v: View) {
    root.className = v.style === "edged" ? `row edged ${v.edge}` : v.style;
    edged = v.style === "edged" ? {edge: v.edge, cap: v.cap ?? 0} : null;
    root.style.setProperty("--row-cap", `${edged?.cap ?? 0}px`);
    const body = v.style === "shape" && v.shape ? renderShapes(v.cells, v.shape) : renderRow(v.cells);
    root.replaceChildren(...(edged ? [edgeOutline(), ...body] : body));
    drawEdge();
}

// The Go side moves the window itself when the window manager can't (Linux
// mini bar over the top bar); elsewhere it ignores this and Wails drags.
document.addEventListener("mousedown", (e) => {
    if (e.button === 0) void Events.Emit("pctemp:drag", "");
});
document.addEventListener("dblclick", (e) => {
    if (e.button === 0) void Events.Emit("pctemp:open-dashboard", "");
});

Events.On("pctemp:view", (ev) => render(ev.data as View));
// Ask for the first view now that we're listening.
void Events.Emit("pctemp:ready", "");
