// What Tingly Box hands @tingly/projects: its fetch, routes and toasts, and
// the package's strings. Shared by the Projects pages (ProjectsRoute) and the
// Projects sidebar (ProjectsNav); both are lazy, so the package, its strings
// and everything they import stay out of the eager bundle.
import type { ProjectsHost } from '@tingly/projects';
import i18n from '@/i18n';
import { notify } from '@/utils/notify';
import { notifyProjectsChanged, projectsDownloadLink, projectsFetch } from '@/services/projectsApi';
import { host } from '@/host';
import { projectEventOptions, subscribeProjectsEvents } from '@/services/projectsEvents';
import { readProjectsList } from '@/services/projectsList';
import { imHost } from './imHost';
import { remoteHostName } from '@/features/remoteHosts/useRemoteHosts';
import { sessionSlots } from './session/sessionSlots';

// The package's own strings live in the `projects` namespace, apart from
// Tingly Box's (they share key names such as projects.*, common.*, nav.*).
// The i18n backend (src/i18n) fetches them for the current language and its
// English fallback only; asking here, when this chunk loads, starts the fetch
// before the pages render (their useTranslation('projects') would otherwise
// wait for it). A language switch fetches the new language's bundle first.
// (The transcript inside the thread view uses projects.transcript.* in the
// default namespace, which ships with Tingly Box's own bundles.)
// The composer's strings (@tingly/composer) are a namespace of their own.
void i18n.loadNamespaces(['projects', 'composer']);

export const projectsHost: ProjectsHost = {
    fetch: projectsFetch,
    eventOptions: projectEventOptions,
    // Downloads stream through a signed link; the desktop window saves through the shell.
    download: { link: projectsDownloadLink, saveBlob: (blob, name) => host.saveFile(blob, name) },
    paths: {
        list: '/projects',
        project: (id) => `/projects/${id}`,
        // A remote host's folder is the same page, for that host's folders
        // (.design/remote-hosts.md D14).
        folder: (path, host) => {
            const q = new URLSearchParams();
            if (path) q.set('path', path);
            if (host) q.set('host', host);
            const s = q.toString();
            return s ? `/projects/folder?${s}` : '/projects/folder';
        },
        // Chats are bound on the bot page, next to the bots that carry them.
        im: '/bots/overview',
    },
    // The rail's waiting dot keeps the all-projects stream open on every
    // page; the Projects pages share that one connection.
    allEvents: (onEvent, onReopen) => subscribeProjectsEvents((ev) => onEvent(ev as Parameters<typeof onEvent>[0]), onReopen),
    // The rail's waiting dot reads the same list: one read serves both.
    readProjects: () => readProjectsList() as unknown as ReturnType<NonNullable<ProjectsHost['readProjects']>>,
    // The rail's waiting dot is the nav that reflects projects.
    onProjectsChanged: notifyProjectsChanged,
    notify: (message, severity = 'info') => {
        notify.show(severity, message);
    },
    embedded: true,
    // Folder sessions run through Claude Code profiles and show their route.
    session: sessionSlots,
    // Chat bots and their chats come from Remote; bindings are Projects' own.
    im: imHost,
    hostName: remoteHostName,
};
