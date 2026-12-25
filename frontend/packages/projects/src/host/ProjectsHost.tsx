import { createContext, useCallback, useContext, type ReactNode } from 'react';
import { setApiFetch, type ProjectSummary, type Thread, type ThreadEvent } from '../client';
import { HostNotifyProvider, type Notify } from '../hooks/useNotify';
import { setAllEventsSource, setProjectListSource } from '../hooks/projectListStore';
import type { EventSourceOptions } from '../client/sharedEvents';
import type { ProjectEvent } from '../hooks/useProjectEvents';
import { setDownloadHost, type DownloadHost } from '../utils/download';

/**
 * What the Projects pages need from the app they run in. The standalone app
 * and an embedding host (Tingly Box) each provide one, so the pages never
 * assume where they are mounted or how requests are authenticated.
 */
export interface ProjectsHost {
    /**
     * fetch with the host's authentication. Includes library downloads.
     * Defaults to the browser's fetch.
     */
    fetch?: typeof fetch;
    eventOptions?: () => Promise<EventSourceOptions>;
    /**
     * How files are saved (utils/download). A host whose `fetch` adds an
     * Authorization header gives `link`, a URL the browser can follow
     * without it, so a download streams to disk under its own name; without
     * it the file's own URL is followed.
     */
    download?: DownloadHost;
    /** Where the Projects pages live in the host's router. */
    paths: {
        list: string;
        project: (id: string) => string;
        /** A working folder, optionally scoped to a path and an open session (the page reads `path`, `session`, `new`, `add` and `host` from its query); `host` names a remote host's folder (D14). */
        folder: (path?: string, host?: string) => string;
        /** The IM settings view. Only with `im`. */
        im?: string;
    };
    /**
     * Joins the host's all-projects event stream (`/api/v1/projects/events`),
     * when it keeps one open anyway (Tingly Box's nav reads it on every
     * page): the pages share that connection instead of opening their own.
     * onReopen runs on first ready and reconnect. Returns the leave function. Without
     * it the pages open the stream themselves.
     */
    allEvents?: (onEvent: (ev: ProjectEvent) => void, onReopen: () => void) => () => void;
    /**
     * Reads the project list (`GET /api/v1/projects`) through the host, when
     * the host reads it too (Tingly Box's rail dot): the two share reads
     * instead of each asking. The host must answer from the server whenever
     * a write or a stream frame may have changed the list since. Without it
     * the pages read the list themselves.
     */
    readProjects?: () => Promise<{ projects: ProjectSummary[] }>;
    /** A project was created, changed or deleted: refresh any navigation that lists projects. */
    onProjectsChanged?: () => void;
    /**
     * Shows a toast in the host's own notification system. Without it the
     * pages use their nearest NotificationProvider (the standalone app's).
     */
    notify?: Notify;
    /**
     * The pages sit inside the host's own layout, which already pads for its
     * navigation and has no Projects sidebar. The pages then drop the room
     * they keep for the standalone app's floating sidebar button and link
     * back to the project list themselves.
     */
    embedded?: boolean;
    /** The host's parts of a folder session; none in the standalone app. */
    session?: SessionSlots;
    /**
     * IM chats (TEP #2143): the bots and chats a host can reach. Without it
     * (the standalone app) Projects shows no IM binding UI at all.
     */
    im?: ImHost;
    /**
     * Other machines whose projects the server lists with this one's
     * (Tingly Box's remote hosts, .design/remote-hosts.md D14): their ids are
     * `<host>~<id>`. Names a host for the few places that show which machine
     * (a dialog creating something there). Without it a host is named by its id.
     */
    hostName?: (hostId: string) => string | undefined;
}

/** An IM bot the host has connected. */
export interface ImBot {
    uuid: string;
    name: string;
    platform: string;
    /** Whether the bot is running and can receive messages. */
    online: boolean;
}

/** What a host knows about one chat, for labelling it where a binding or message only holds its id. */
export interface ImChatInfo {
    alias?: string;
    /** The id to display (the platform prefix stripped). */
    displayId: string;
    group: boolean;
    /** The host has listed every bot and chat and this one is no longer among them (or its bot is gone). */
    deleted?: boolean;
}

/** A chat a bot has seen: a person's private chat or a group. */
export interface ImChat {
    botUuid: string;
    platform: string;
    /** The platform's chat id; with `platform` it is the binding's key. */
    chatId: string;
    /** The chat's alias (the user's, or the platform's name as default); empty when it has none. */
    alias?: string;
    /** `平台 · alias · id` (group chats: `平台群 · alias · id`) as plain text, for toasts and labels. */
    title: string;
    kind: 'direct' | 'group';
    /** Whether the bot may use the chat: `ok`, `blocked` in access control, or a private chat not yet `unpaired`. */
    state: 'ok' | 'blocked' | 'unpaired';
}

/**
 * What an embedding host knows about IM: its bots and the chats they have
 * seen (Tingly Box's Remote data). Bindings themselves are Projects' own.
 */
export interface ImHost {
    listBots: () => Promise<ImBot[]>;
    listChats: (bot: ImBot) => Promise<ImChat[]>;
    /** A platform's display name ("Telegram"); defaults to the id capitalised. */
    platformLabel?: (platform: string) => string;
    /** A platform's logo at `size` px; defaults to a coloured initial. */
    platformIcon?: (platform: string, size: number, colored?: boolean) => ReactNode;
    /**
     * What the host knows about a chat it has seen: alias, bare id and whether
     * it is a group. `botUuid` (a binding's bot) lets the host also say the bot
     * itself is gone. Undefined while it does not know yet.
     */
    chatInfo?: (platform: string, chatId: string, botUuid?: string) => ImChatInfo | undefined;
    /** Lets views re-render when `chatInfo` learns more (the host loads its chats lazily). */
    subscribeChatInfo?: (onChange: () => void) => () => void;
    chatInfoVersion?: () => number;
    /** The host's access-control dialog for a bot (who may use it); the "Access" button shows only with it. */
    accessDialog?: (p: { bot: ImBot; onClose: () => void }) => ReactNode;
}

/** How a folder session launches: a host's profile and the model it asks for ("" is the default). */
export interface SessionLaunch {
    profile: string;
    model: string;
}

/**
 * A host's own parts of a folder session. Projects knows a profile only as a
 * name; a host with profiles (Tingly Box) supplies the pickers and the status
 * line that understand them.
 */
export interface SessionSlots {
    /** Pickers for how a session launches, in the message box strip of a new session and of an open one. */
    workerLaunchPickers?: (p: { profileOverride: string | null; projectProfile: string; model: string; onChange: (profile: string | null, model: string) => void; disabled?: boolean }) => ReactNode;
    /**
     * The launch picker. `toolbar` (default) is the quiet composer-strip form;
     * `field` is the bordered form control to sit among settings fields.
     */
    launchPickers?: (p: { value: SessionLaunch; onChange: (next: SessionLaunch) => void; disabled?: boolean; variant?: 'toolbar' | 'field' }) => ReactNode;
    /** In a session's or the coordinator's composer toolbar: its quota ring. */
    quotaRing?: (p: { session: Thread; events: ThreadEvent[] }) => ReactNode;
    /**
     * Extra cards for a thread's info rail and the coordinator's Status tab,
     * shown after Usage. `launch` is the profile and model tier the thread's
     * next turn runs with. Called while a page renders: return an element and
     * keep any request or state inside the component it returns.
     */
    railCards?: (p: { thread: Thread; launch: SessionLaunch }) => ReactNode;
}

const Ctx = createContext<ProjectsHost | null>(null);

export function ProjectsHostProvider({ host, children }: { host: ProjectsHost; children: ReactNode }) {
    // The API client is module-level, so it learns the host's fetch here,
    // before any page below renders and requests anything.
    setApiFetch(host.fetch);
    setDownloadHost(host.download);
    setAllEventsSource(host.allEvents);
    setProjectListSource(host.readProjects);
    const content = <Ctx.Provider value={host}>{children}</Ctx.Provider>;
    return host.notify ? <HostNotifyProvider notify={host.notify}>{content}</HostNotifyProvider> : content;
}

/**
 * Fired on window whenever a page reports a project change, so the package's
 * own navigation (ProjectsSidebar) refreshes without the host relaying it.
 */
export const PROJECTS_CHANGED = 'tingly-projects:changed';

export function useProjectsHost(): ProjectsHost & { onProjectsChanged: () => void; embedded: boolean } {
    const host = useContext(Ctx);
    const hostChanged = host?.onProjectsChanged;
    // Stable while the host's callback is: pages list it in effect dependencies.
    const onProjectsChanged = useCallback(() => {
        window.dispatchEvent(new Event(PROJECTS_CHANGED));
        hostChanged?.();
    }, [hostChanged]);
    if (!host) throw new Error('useProjectsHost outside ProjectsHostProvider');
    return { ...host, onProjectsChanged, embedded: host.embedded ?? false };
}

/** The name of the remote host `hostId` (ProjectsHost.hostName); undefined for this machine. */
export function useHostName(hostId: string | undefined): string | undefined {
    const host = useContext(Ctx);
    return hostId ? host?.hostName?.(hostId) ?? hostId : undefined;
}
