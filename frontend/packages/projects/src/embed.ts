// What a host app (Tingly Box) mounts to embed Projects. The host wraps the
// separately loaded pages in ProjectsHostProvider, which tells them where they are routed and
// which fetch carries its authentication. Their strings are in the i18next
// namespace `projects`: the host adds the bundles from
// `@tingly/projects/locales/{en,zh,ru}` under that namespace before rendering.
export { ProjectsHostProvider, type ImBot, type ImChat, type ImChatInfo, type ImHost, type ProjectsHost, type SessionLaunch, type SessionSlots } from './host/ProjectsHost';
// The machine a page works on, for a host's slots that read per-machine data
// (Tingly Box's launch picker and quota ring read that host's profiles).
export { MachineProvider, useMachine } from './host/machine';
// Projects' profile API, for a host's launch picker and quota views.
export { launchProfiles, type LaunchProfile, type LaunchModels, type LaunchModelTier, type LaunchRoute } from './client/profiles';
export type { Thread, ThreadEvent } from './client';
// The host renders its own bot list using the shared bindings.
export { BotChatsProvider, useBotChats } from './components/im/BotChats';
// Where a bound chat opens (its thread, folder session or project), for a host's own chats table.
export { chatKey, imDestination } from './components/im/useImBindings';
// The browser-notification engine's strings and routes, from the host surface.
export { NotificationsBridge } from './notifications/NotificationsBridge';
export { ProjectsSidebar, type ProjectsSidebarSection } from './components/ProjectsSidebar';
export { ControlTooltip } from '@tingly/ui/components/ControlTooltip';
export { composerPickerMenuProps } from './components/composerPicker';
export { TailText } from './components/TailText';
export { groupHref, pickGroup } from './utils/folderGroups';
// For the cards a host adds to the thread rail (`SessionSlots.railCards`).
export { Fact, RailCard } from './components/project/threads/infoRail';
