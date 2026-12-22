/** Diameter of a node's circle, which sits at the top centre of the node with its text below. */
export const CIRCLE = 76;
export const STEP_HEIGHT = CIRCLE + 58;
const STEP_WIDTH = 168;
const MAX_SINGLE_WIDTH = 260;
const GAP_X = 40;
const GAP_Y = 48;
const PAD = 16;
/** Room under the last row for the zoom controls. */
const CONTROLS = 48;

export type Side = 'left' | 'right' | 'top' | 'bottom';

export interface FlowSpot {
  x: number;
  y: number;
  /** The side the edge from the previous node arrives at. */
  enter: Side;
  /** The side the edge to the next node leaves from. */
  exit: Side;
}

export interface FlowLayout {
  spots: FlowSpot[];
  nodeWidth: number;
  width: number;
  height: number;
}

/**
 * Places a chain of nodes in rows that alternate direction, so each node sits next to the one before
 * it and every edge is a short straight line. `lastHeight` is the height of the final node.
 */
export function flowLayout(count: number, available: number, lastHeight: number): FlowLayout {
  const columns = Math.max(1, Math.floor((available - 2 * PAD + GAP_X) / (STEP_WIDTH + GAP_X)));
  const nodeWidth = columns > 1 ? STEP_WIDTH : Math.max(160, Math.min(available - 2 * PAD, MAX_SINGLE_WIDTH));
  const spots = Array.from({ length: count }, (_, i): FlowSpot => {
    const row = Math.floor(i / columns);
    const place = i % columns;
    const forward = row % 2 === 0;
    const column = forward ? place : columns - 1 - place;
    return {
      x: PAD + column * (nodeWidth + GAP_X),
      y: PAD + row * (STEP_HEIGHT + GAP_Y),
      enter: place === 0 ? 'top' : forward ? 'left' : 'right',
      exit: place === columns - 1 ? 'bottom' : forward ? 'right' : 'left',
    };
  });
  const used = Math.min(columns, count);
  return {
    spots,
    nodeWidth,
    width: 2 * PAD + used * nodeWidth + (used - 1) * GAP_X,
    height: (spots[count - 1]?.y ?? 0) + Math.max(lastHeight, count > columns ? 0 : STEP_HEIGHT) + PAD + CONTROLS,
  };
}
