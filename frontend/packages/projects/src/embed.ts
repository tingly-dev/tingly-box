// What a host app (Tingly Box) mounts to embed Projects. The host wraps the
// pages in ProjectsHostProvider, which tells them where they are routed and
// which fetch carries its authentication. Their strings are in the i18next
// namespace `projects`: the host adds the bundles from
// `@tingly/projects/locales/{en,zh,ru}` under that namespace before rendering.
export { ProjectsHostProvider, type ImBot, type ImChat, type ImChatInfo, type ImHost, type ProjectsHost, type SessionLaunch, type SessionSlots } from './host/ProjectsHost';
export type { DownloadHost } from './utils/download';
// The machine a page works on, for a host's slots that read per-machine data
// (Tingly Box's launch picker and quota ring read that host's profiles).
export { MachineProvider, useMachine } from './host/machine';
// Projects' profile API, for a host's launch picker and quota views.
export { launchProfiles, type LaunchProfile, type LaunchModels, type LaunchModelTier, type LaunchRoute } from './client/profiles';
export type { Thread, ThreadEvent } from './client';
export { default as ProjectsPage } from './pages/ProjectsPage';
export { default as ProjectPage } from './pages/ProjectPage';
export { default as WorkdirPage } from './pages/WorkdirPage';
export { default as ProjectsHomePage, default as WorkspaceHomePage } from './pages/ProjectsHomePage';
export { default as ImSettingsPage } from './pages/ImSettingsPage';
// One bot's chats and their bindings, for a host page that lists its bots
// itself (Tingly Box's bot page): one provider, then <BotChats> per bot.
export { BotChats, BotChatsProvider, useBotChats } from './components/im/BotChats';
// Where a bound chat opens (its thread, folder session or project), for a host's own chats table.
export { chatKey, imDestination } from './components/im/useImBindings';
// The browser-notification engine's strings and routes, from the host surface.
export { NotificationsBridge } from './notifications/NotificationsBridge';
export {
    ProjectsSidebar,
    type ProjectsSidebarProps,
    type ProjectsSidebarRow,
    type ProjectsSidebarSection,
} from './components/ProjectsSidebar';
// The original names remain available to existing hosts.
export {
    PaneLayout, useSidePane, type SidePane,
    PaneLayout as WorkspaceLayout, useSidePane as useWorkspacePane, type SidePane as WorkspacePane,
} from './components/panes/PaneLayout';
export { Composer, type ComposerProps } from './components/Composer';
export { ControlTooltip } from './components/ControlTooltip';
export { composerPickerLabelSx, composerPickerMenuProps } from './components/composerPicker';
export { TailText, keepTailChars } from './components/TailText';
export { StatusGroups, StatusHeading, type StatusGroup, type StatusRow } from './components/project/threads/StatusGroups';
export { timeAgo } from './utils/format';
export { groupHref, pickGroup } from './utils/folderGroups';
// For the cards a host adds to the thread rail (`SessionSlots.railCards`).
export { Fact, RailCard } from './components/project/threads/infoRail';
