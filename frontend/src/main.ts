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
    style: "row" | "rounded" | "shape";
    cells: Cell[];
    shape?: Shape;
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

function render(v: View) {
    root.className = v.style;
    root.replaceChildren(...(v.style === "shape" && v.shape ? renderShapes(v.cells, v.shape) : renderRow(v.cells)));
}

Events.On("pctemp:view", (ev) => render(ev.data as View));
// Ask for the first view now that we're listening.
void Events.Emit("pctemp:ready", "");
