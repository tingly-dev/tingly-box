import type { ReactNode } from 'react';

export interface LayoutProps {
    children?: ReactNode;
}

export type GatewayGroup = 'Claude Code' | 'Agents' | 'Team' | 'API' | 'MCP' | 'Power-ups';

export type NavGroup = GatewayGroup | 'dashboardOverview' | 'teamUsage';

export interface NavItemBase {
    group?: NavGroup;
    experimental?: boolean;
    type?: undefined;
    path: string;
    label: string;
    icon?: ReactNode;
    subtitle?: string;
    /**
     * Opens a group: this link is the "+" of a header titled with this text,
     * and the rows up to the next plain divider are the group's (GroupedNav).
     */
    sectionActionFor?: string;
    /** A second icon button on that header, next to the "+" (Design's Trash). */
    /** Where the header's title links to (Design's overview). */
    sectionTo?: string;
    sectionToLabel?: string;
    /** Show a shortcut to the overview's search input. */
    sectionSearchLabel?: string;
    sectionExtra?: { path: string; label: string; icon: ReactNode };
    /**
     * Optional short status count rendered right-aligned on the label's own
     * line (e.g. "2/3"), with `tooltip`-style hover text spelling it out.
     * Use this instead of `subtitle` for a live number, so the row stays
     * one line like its siblings; `subtitle` is for identity text (a
     * profile's id) that belongs under the name.
     */
    count?: { value: string; title: string };
    /** Optional descriptive copy shown as a delayed hover tooltip on the sidebar item. */
    tooltip?: string;
    /**
     * Like `tooltip` but without the info marker: a description for rows
     * whose name already says what they are (an agent's one-line summary).
     */
    hint?: string;
    /**
     * Hidden-scenario id this row can be hidden by. The sidebar's edit mode
     * shows a visibility toggle for it; outside edit mode a `hidden` row
     * isn't rendered at all.
     */
    hideId?: string;
    hidden?: boolean;
    /** Set on rows that can be pinned to the top of the list (hover shows a pin). */
    pinId?: string;
    pinned?: boolean;
    /**
     * Optional override for "is this item active": receives the current
     * pathname, returns whether this item should highlight. Defaults to an
     * exact match on `path`. Use this for an item whose route has a dynamic
     * segment or sub-pages (e.g. `/projects/...`) so the row stays highlighted —
     * and the parent activity stays selected — across the whole sub-tree.
     */
    match?: (pathname: string) => boolean;
    /** A row that acts in place instead of navigating (the Design list's "Show all"). */
    onActivate?: () => void;
}

export interface NavDivider {
    type: 'divider';
    /** Inside a group (under a `sectionActionFor` header): splits kinds of rows, the group goes on. */
    sub?: boolean;
}

export type NavItem = NavItemBase | NavDivider;

/**
 * A second-level entry inside an expandable rail item (Gateway → Agent, Team,
 * Tools). It opens one page and gives the sidebar a slice of the
 * activity's rows: the rows whose `group` is in `groups`.
 */
export interface RailSection {
    key: string;
    label: string;
    icon: ReactNode;
    /** Where the rail entry opens. */
    defaultPath: string;
    groups: NavGroup[];
    /** Rows without a group (pinned agents) belong here. */
    ungrouped?: boolean;
    /** Pages of this section that have no sidebar row (a deleted team's URL, /mcp/sources). */
    claims?: (pathname: string) => boolean;
    /** Drawn under the section's rows, in the same scroll (Team's Remote tree). `onNavigate` closes a drawer or flyout. */
    footer?: (onNavigate: () => void) => ReactNode;
}

export interface ActivityItem {
    key: string;
    icon: ReactNode;
    label: string;
    /** A shorter name for the 72px-wide rail, where long translations are cut; `label` stays the tooltip and the sidebar title. */
    railLabel?: string;
    path?: string;
    children?: NavItem[];
    // Default path to use when there's no saved path in memory
    defaultPath?: string;
    /**
     * Not a rail icon: the activity is opened from elsewhere (System, from the
     * gear at the foot of the rail) but still owns its sidebar and lights up
     * its pages' routes.
     */
    railHidden?: boolean;
    /** Something here needs the user: a dot on the rail icon, with this as its hover text. */
    attention?: string;
    /**
     * Renders the sidebar body in place of the `children` rows, for an
     * activity whose sidebar lists things rather than pages (Projects lists
     * projects and working folders). `children` still decide which routes
     * light this activity up. `onNavigate` closes a drawer or flyout.
     */
    sidebar?: (onNavigate: () => void) => ReactNode;
    /**
     * Second-level entries shown in the rail itself, as rail rows of their
     * own between dividers, and the sidebar shows only the open section's rows
     * (`railSections.ts`). `children` stays the whole tree (the phone sheet).
     */
    sections?: RailSection[];
    /**
     * Puts this item in a rail group (Workspace → Design, Projects): the
     * adjacent items with the same group key are set off by dividers like
     * `sections` (no header; the label names the `role="group"`), and each
     * stays its own activity with its own sidebar. Only the rail reads it;
     * phone tabs and More list the items.
     */
    railGroup?: { key: string; label: string };
    /** A rule above this item in the rail, starting a new block (Credentials). */
    railDivider?: boolean;
}
