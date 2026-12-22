import { useEffect, useMemo, useRef, useState } from 'react';
import {
  BaseEdge,
  Background,
  Controls,
  EdgeLabelRenderer,
  Handle,
  MiniMap,
  Position,
  ReactFlow,
  useReactFlow,
  type Edge,
  type EdgeProps,
  type MiniMapNodeProps,
  type Node,
  type NodeProps,
} from '@xyflow/react';
import '@xyflow/react/dist/style.css';
import { CircleDashed, Flame, GitPullRequest, MessageSquareText, SquareTerminal } from 'lucide-react';

import { Badge } from '@/components/ui/Badge';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import {
  edgeWidth,
  formatTimes,
  formatTokens,
  openedPRs,
  prPlace,
  type SessionFlow as Flow,
  type SessionPR,
  type UsagePrompt,
} from '@/lib/claudeUsage';
import { CIRCLE, STEP_HEIGHT, flowLayout, type FlowSpot } from '@/lib/flowLayout';
import { cn } from '@/lib/utils';
import { PROMPT_LEVELS, formatCount, formatDate, formatShortDate } from './format';

const MAX_HEIGHT = 640;
/** Below this width the minimap would cover the steps. */
const MINIMAP_FROM = 560;
/** Space left around a node panned into view; clears the zoom controls. */
const REVEAL_GAP = 56;
const OUTCOME = 'outcome';

const CIRCLE_STYLE =
  'bg-card relative flex shrink-0 flex-col items-center justify-center gap-0.5 rounded-full border-2 shadow-sm transition-colors';

const LEVEL_COLOR = { heavy: 'var(--warning)', veryHeavy: 'var(--destructive)' };
const LEVEL_CIRCLE = {
  heavy: 'border-warning bg-[color-mix(in_srgb,var(--warning)_12%,var(--card))]',
  veryHeavy: 'border-destructive bg-[color-mix(in_srgb,var(--destructive)_14%,var(--card))]',
};
const LEVEL_TEXT = { heavy: 'text-warning', veryHeavy: 'text-destructive' };

/** React Flow's own colours, mapped to the app's tokens. */
const THEME = {
  // It follows the system otherwise, not the theme picked in the app.
  colorScheme: 'inherit',
  '--xy-background-color': 'transparent',
  '--xy-background-pattern-color': 'var(--border)',
  '--xy-controls-button-background-color': 'var(--card)',
  '--xy-controls-button-background-color-hover': 'var(--accent)',
  '--xy-controls-button-color': 'var(--foreground)',
  '--xy-controls-button-color-hover': 'var(--foreground)',
  '--xy-controls-button-border-color': 'var(--border)',
  '--xy-minimap-background-color': 'var(--card)',
  '--xy-minimap-mask-background-color': 'color-mix(in srgb, var(--background) 65%, transparent)',
  '--xy-attribution-background-color': 'transparent',
} as React.CSSProperties;

type StepData = { step: UsagePrompt; number: number; median: number; prs: SessionPR[]; last: boolean; spot: FlowSpot };
type StepFlowNode = Node<StepData, 'step'>;
type OutcomeFlowNode = Node<{ flow: Flow; spot: FlowSpot }, 'outcome'>;
type FlowNode = StepFlowNode | OutcomeFlowNode;
type TokenFlowEdge = Edge<{ step: UsagePrompt; width: number }, 'tokens'>;

const nodeTypes = { step: StepNode, outcome: OutcomeNode };
const edgeTypes = { tokens: TokenEdge };

/** One session on a canvas: a node per step, the tokens used after it on the edge, and its result last. */
export default function FlowGraph({ flow, title, median }: { flow: Flow; title: string; median: number }) {
  const box = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState(0);

  useEffect(() => {
    const observer = new ResizeObserver(([entry]) => setWidth(Math.floor(entry.contentRect.width)));
    observer.observe(box.current);
    return () => observer.disconnect();
  }, []);

  const outcomeHeight = Math.max(STEP_HEIGHT, CIRCLE + 40 + 20 * flow.prs.length);
  const layout = useMemo(
    () => flowLayout(flow.steps.length + 1, width, outcomeHeight),
    [flow.steps.length, width, outcomeHeight],
  );
  const { nodes, edges } = useMemo(() => buildGraph(flow, median, layout), [flow, median, layout]);
  const height = Math.min(layout.height, MAX_HEIGHT);

  return (
    <div ref={box} style={{ height }} className="bg-muted/20 overflow-hidden rounded-lg border">
      {width > 0 && (
        <ReactFlow<FlowNode, TokenFlowEdge>
          // A new width can change the columns, so start again from the first step.
          key={`${layout.nodeWidth}-${layout.width}`}
          aria-label={`Steps of ${title}`}
          role="group"
          style={THEME}
          nodes={nodes}
          edges={edges}
          nodeTypes={nodeTypes}
          edgeTypes={edgeTypes}
          defaultViewport={{ x: Math.max(0, (width - layout.width) / 2), y: 0, zoom: 1 }}
          minZoom={0.2}
          maxZoom={1.5}
          translateExtent={[
            [-width / 2, -MAX_HEIGHT / 2],
            [layout.width + width / 2, layout.height + MAX_HEIGHT / 2],
          ]}
          // The wheel keeps scrolling the page; hold ⌘ or pinch to zoom.
          zoomOnScroll={false}
          preventScrolling={false}
          nodesDraggable={false}
          nodesConnectable={false}
          nodesFocusable={false}
          edgesFocusable={false}
          elementsSelectable={false}
          deleteKeyCode={null}
          selectionKeyCode={null}
          // Space must open the focused step, not pan.
          panActivationKeyCode={null}
        >
          <Background gap={20} />
          <Controls showInteractive={false} orientation="horizontal" />
          {layout.height > MAX_HEIGHT && width >= MINIMAP_FROM && (
            <MiniMap<FlowNode>
              pannable
              className="rounded-md border"
              style={{ width: 96, height: 96 }}
              nodeColor={miniMapColor}
              nodeComponent={MiniMapCircle}
            />
          )}
        </ReactFlow>
      )}
    </div>
  );
}

function buildGraph(flow: Flow, median: number, { spots, nodeWidth }: ReturnType<typeof flowLayout>) {
  const opened = openedPRs(flow);
  const largest = Math.max(...flow.steps.map((s) => s.total));
  const place = (id: string, spot: FlowSpot) => ({
    id,
    position: { x: spot.x, y: spot.y },
    width: nodeWidth,
    // React Flow turns pointer events off on nodes that cannot be selected or dragged.
    style: { pointerEvents: 'all' as const },
  });
  const last = flow.steps.length - 1;
  const nodes: FlowNode[] = flow.steps.map((step, i) => {
    const number = flow.omittedSteps + i + 1;
    const prs = opened.filter((pr) => pr.step === number);
    return {
      ...place(String(i), spots[i]),
      type: 'step',
      height: STEP_HEIGHT,
      data: { step, number, median, prs, last: i === last, spot: spots[i] },
    };
  });
  nodes.push({ ...place(OUTCOME, spots[last + 1]), type: 'outcome', data: { flow, spot: spots[last + 1] } });
  const edges = flow.steps.map(
    (step, i): TokenFlowEdge => ({
      id: `tokens-${i}`,
      type: 'tokens',
      source: String(i),
      target: i === last ? OUTCOME : String(i + 1),
      data: { step, width: edgeWidth(step.total, largest) },
    }),
  );
  return { nodes, edges };
}

function miniMapColor({ data }: FlowNode): string {
  if ('flow' in data) return openedPRs(data.flow).length > 0 ? 'var(--success)' : 'var(--muted-foreground)';
  return data.step.level ? LEVEL_COLOR[data.step.level] : 'var(--primary)';
}

const POSITION = { left: Position.Left, right: Position.Right, top: Position.Top, bottom: Position.Bottom };

function MiniMapCircle({ x, y, width, color }: MiniMapNodeProps) {
  return <circle cx={x + width / 2} cy={y + CIRCLE / 2} r={CIRCLE / 2 + 8} fill={color} />;
}

/** Where an edge attaches: on the circle at the sides and top, under the text at the bottom. */
function Port({ type, side }: { type: 'source' | 'target'; side: FlowSpot['enter'] }) {
  const style = side === 'left' || side === 'right' ? { top: CIRCLE / 2, [side]: `calc(50% - ${CIRCLE / 2}px)` } : undefined;
  return <Handle type={type} position={POSITION[side]} style={style} className="pointer-events-none! opacity-0" />;
}

/** The tokens used after a step, as an arrow whose thickness follows the amount. */
function TokenEdge({ id, sourceX, sourceY, targetX, targetY, data: { step, width } }: EdgeProps<TokenFlowEdge>) {
  const color = width === 0 ? 'var(--muted-foreground)' : step.level ? LEVEL_COLOR[step.level] : 'var(--primary)';
  const across = Math.abs(targetX - sourceX) > Math.abs(targetY - sourceY);
  const direction = Math.sign(across ? targetX - sourceX : targetY - sourceY);
  // The head is always wider than the line, so the direction shows on thick edges too.
  const half = width / 2 + 5;
  const back = -direction * (width / 2 + 7);
  const line = across ? `M ${sourceX},${sourceY} H ${targetX + back}` : `M ${sourceX},${sourceY} V ${targetY + back}`;
  const head = across
    ? `${targetX},${targetY} ${targetX + back},${targetY - half} ${targetX + back},${targetY + half}`
    : `${targetX},${targetY} ${targetX - half},${targetY + back} ${targetX + half},${targetY + back}`;
  const label = across
    ? `translate(-50%, -100%) translate(${(sourceX + targetX) / 2}px, ${sourceY - half - 1}px)`
    : `translate(0, -50%) translate(${sourceX + half + 6}px, ${(sourceY + targetY) / 2}px)`;
  return (
    <>
      <BaseEdge
        id={id}
        path={line}
        interactionWidth={0}
        style={{ stroke: color, strokeWidth: width || 1.5, strokeDasharray: width === 0 ? '4 4' : undefined }}
      />
      <polygon points={head} fill={color} />
      <EdgeLabelRenderer>
        {/* Each step says its tokens to screen readers itself. */}
        <span aria-hidden style={{ transform: label }} className="absolute text-xs font-semibold whitespace-nowrap tabular-nums">
          {formatTokens(step.total)}
        </span>
      </EdgeLabelRenderer>
    </>
  );
}

function LevelBadge({ level }: { level: NonNullable<UsagePrompt['level']> }) {
  const { badge, label } = PROMPT_LEVELS[level];
  return (
    <Badge variant={badge} className="gap-1 px-2 py-0.5 text-[0.65rem]">
      <Flame aria-hidden /> {label}
    </Badge>
  );
}

/**
 * Pans a node into view when the keyboard focuses it. This works from graph coordinates because the
 * browser has already scrolled to the node by then, and React Flow undoes that scroll.
 */
function useReveal(nodeX: number, nodeY: number) {
  const { getViewport, setViewport } = useReactFlow();
  return (e: React.FocusEvent<HTMLElement>) => {
    if (!e.target.matches(':focus-visible')) return;
    const canvas = e.currentTarget.closest('.react-flow');
    const node = e.currentTarget.closest<HTMLElement>('.react-flow__node');
    const { x, y, zoom } = getViewport();
    const shift = (start: number, size: number, room: number) =>
      start < 0 ? REVEAL_GAP - start : start + size > room ? Math.max(room - REVEAL_GAP - start - size, REVEAL_GAP - start) : 0;
    const dx = shift(nodeX * zoom + x, node.offsetWidth * zoom, canvas.clientWidth);
    const dy = shift(nodeY * zoom + y, node.offsetHeight * zoom, canvas.clientHeight);
    if (dx || dy) setViewport({ x: x + dx, y: y + dy, zoom });
  };
}

function StepNode({ data: { step, number, median, prs, last, spot }, positionAbsoluteX, positionAbsoluteY }: NodeProps<StepFlowNode>) {
  const reveal = useReveal(positionAbsoluteX, positionAbsoluteY);
  const Icon = step.command ? SquareTerminal : MessageSquareText;
  const kind = step.command ? 'Command' : 'Prompt';

  return (
    <>
      <Port type="target" side={spot.enter} />
      <Popover>
        <PopoverTrigger asChild>
          <button
            type="button"
            onFocus={reveal}
            className="group flex w-full cursor-pointer flex-col items-center gap-1.5 text-center outline-none"
          >
            <span
              style={{ width: CIRCLE, height: CIRCLE }}
              className={cn(
                CIRCLE_STYLE,
                step.level && LEVEL_CIRCLE[step.level],
                'group-hover:border-ring group-focus-visible:border-ring group-focus-visible:ring-ring/50 group-focus-visible:ring-[3px]',
              )}
            >
              <span className="text-lg leading-none font-semibold tabular-nums">
                <span className="sr-only">Step </span>
                {number}
              </span>
              {step.level ? (
                <Flame aria-hidden className={cn('size-4', LEVEL_TEXT[step.level])} />
              ) : (
                <Icon aria-hidden className="text-muted-foreground size-4" />
              )}
              {prs.length > 0 && (
                <Badge variant="green" className="bg-card border-success/50 absolute -top-1.5 left-[70%] border gap-1 px-1.5 py-0.5 text-[0.65rem]">
                  <GitPullRequest aria-hidden /> {prs.length === 1 ? `#${prs[0].number}` : `${prs.length} PRs`}
                </Badge>
              )}
            </span>
            <span className="flex w-full flex-col text-xs leading-4">
              <span className="text-muted-foreground truncate">
                <span className="sr-only">{kind} </span>
                {step.level && <span className="text-foreground font-semibold">{PROMPT_LEVELS[step.level].label} · </span>}
                {formatShortDate(step.time)}
              </span>
              <span className={cn('line-clamp-2 [overflow-wrap:anywhere]', step.command && 'font-mono text-[0.7rem]')}>{step.text}</span>
            </span>
            <span className="sr-only">
              {formatTokens(step.total)} tokens until the {last ? 'result' : 'next step'}
            </span>
          </button>
        </PopoverTrigger>
        <PopoverContent
          aria-label={`Step ${number} details`}
          collisionPadding={16}
          className="flex max-h-(--radix-popover-content-available-height) w-96 max-w-[calc(100vw-2rem)] flex-col gap-3 overflow-y-auto text-sm"
        >
          <StepDetail step={step} kind={kind} number={number} median={median} prs={prs} />
        </PopoverContent>
      </Popover>
      <Port type="source" side={spot.exit} />
    </>
  );
}

function StepDetail({
  step,
  kind,
  number,
  median,
  prs,
}: {
  step: UsagePrompt;
  kind: string;
  number: number;
  median: number;
  prs: SessionPR[];
}) {
  const rows: [string, string][] = [
    ['Tokens', step.level ? `${formatTokens(step.total)} (${formatTimes(step.total / median)} your typical prompt)` : formatTokens(step.total)],
    ...(step.context ? [['Largest context', formatTokens(step.context)] as [string, string]] : []),
    ['Cache read', formatTokens(step.tokens.cacheRead)],
    ['Cache write', formatTokens(step.tokens.cacheCreation)],
    ['Output', formatTokens(step.tokens.output)],
    ['Input', formatTokens(step.tokens.input)],
    ['Replies', formatCount(step.replies)],
  ];
  return (
    <>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="text-muted-foreground text-xs">
          {kind} {number} · {formatDate(step.time)}
        </p>
        {step.level && <LevelBadge level={step.level} />}
      </div>
      <div>
        <p className={cn('[overflow-wrap:anywhere] whitespace-pre-wrap', step.command && 'font-mono text-xs')}>{step.text}</p>
        {step.truncated && <p className="text-muted-foreground mt-1 text-xs">Shortened to 500 characters</p>}
      </div>
      <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1 text-xs">
        {rows.map(([label, value]) => (
          <div key={label} className="contents">
            <dt className="text-muted-foreground">{label}</dt>
            <dd className="text-right tabular-nums">{value}</dd>
          </div>
        ))}
        <dt className="text-muted-foreground">Project</dt>
        <dd className="text-right [overflow-wrap:anywhere]">{step.project}</dd>
      </dl>
      {prs.length > 0 && (
        <p className="flex flex-wrap gap-x-2 text-xs">
          First linked here:
          {prs.map((pr) => (
            <PRLink key={pr.url} pr={pr} />
          ))}
        </p>
      )}
    </>
  );
}

function PRLink({ pr }: { pr: SessionPR }) {
  return (
    <a
      href={pr.url}
      target="_blank"
      rel="noreferrer"
      title={pr.repository}
      className="text-primary font-semibold underline-offset-4 hover:underline"
    >
      #{pr.number}
    </a>
  );
}

function OutcomeNode({ data: { flow, spot }, positionAbsoluteX, positionAbsoluteY }: NodeProps<OutcomeFlowNode>) {
  const reveal = useReveal(positionAbsoluteX, positionAbsoluteY);
  return (
    <>
      <Port type="target" side={spot.enter} />
      <div onFocus={reveal}>
        <Outcome flow={flow} />
      </div>
    </>
  );
}

function Outcome({ flow }: { flow: Flow }) {
  const opened = openedPRs(flow);
  const elsewhere = flow.prs.filter((pr) => pr.openedElsewhere);
  const Icon = opened.length > 0 ? GitPullRequest : CircleDashed;
  return (
    <div className="flex flex-col items-center gap-1.5 text-center text-xs leading-4">
      <div
        style={{ width: CIRCLE, height: CIRCLE }}
        className={cn(
          CIRCLE_STYLE,
          opened.length > 0
            ? 'border-success bg-[color-mix(in_srgb,var(--success)_12%,var(--card))]'
            : 'border-muted-foreground/60 border-dashed',
        )}
      >
        <Icon aria-hidden className={cn('size-5', opened.length > 0 ? 'text-success' : 'text-muted-foreground')} />
        <span className="font-semibold">{opened.length === 0 ? 'No PR' : opened.length === 1 ? 'PR' : `${opened.length} PRs`}</span>
      </div>
      {opened.length > 0 && (
        <ul className="flex flex-col gap-0.5">
          {opened.map((pr) => (
            <li key={pr.url}>
              <PRLink pr={pr} /> <span className="text-muted-foreground">{prPlace(pr, flow)}</span>
            </li>
          ))}
        </ul>
      )}
      {elsewhere.length > 0 && (
        <p className="text-muted-foreground flex flex-wrap justify-center gap-x-1.5">
          Also linked, opened in another session:
          {elsewhere.map((pr) => (
            <PRLink key={pr.url} pr={pr} />
          ))}
        </p>
      )}
      {flow.prs.length === 0 && <p className="text-muted-foreground">None linked to this session</p>}
    </div>
  );
}
