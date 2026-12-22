import './styles.css';
import { AGENT_GROUPS, CHANNELS, PROVIDER_GROUPS } from './data/brands';
import { mountFlow } from './flow/stage';
import { startHero } from './hero/hero';
import { startProjectsGraph } from './hero/graph';
import { startDesignGraph } from './hero/design';
import { mountCopyButtons } from './ui/copy';
import { mountIcons } from './ui/icons';
import { renderLogoGroups, renderLogos } from './ui/logos';
import { mountNavHighlight } from './ui/nav';
import { mountReveal } from './ui/reveal';
import { mountSwitchers } from './ui/switcher';
import { mountTabs } from './ui/tabs';

mountSwitchers();
mountIcons();
renderLogoGroups('logos-agents', AGENT_GROUPS, 2);
renderLogoGroups('logos-providers', PROVIDER_GROUPS, 4);
renderLogos('logos-im', CHANNELS, { labelled: false });
mountTabs();
mountCopyButtons();
mountNavHighlight();
mountReveal('.section-head, .feature, .frame:not(.hero .frame), .team-steps li, .brand-group, .doc-links a, .next-steps li');

const hero = document.querySelector<HTMLCanvasElement>('#hero-canvas');
if (hero) {
  startHero(hero, {
    caption: document.getElementById('hero-level'),
    textColumn: document.querySelector<HTMLElement>('.hero-copy'),
    tooltip: document.getElementById('hero-tip'),
  });
}

const flowSvg = document.querySelector<SVGSVGElement>('#flow-svg');
const flowScroll = document.querySelector<HTMLElement>('.flow-scroll');
if (flowSvg && flowScroll) mountFlow(flowSvg, flowScroll);

const graph = document.querySelector<SVGSVGElement>('#pj-graph');
if (graph) startProjectsGraph(graph);

const designGraph = document.querySelector<SVGSVGElement>('#td-graph');
if (designGraph) startDesignGraph(designGraph);
