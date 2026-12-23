// Projects (frontend/packages/projects) mounted inside Tingly Box: the host
// wiring every Projects page renders in. Each page is its own chunk
// (routes/routeChunks.ts); the route table loads this shell next to it, so
// the Workspace home does not download the thread view. See .design/projects.md §3.
import type { ReactNode } from 'react';
import { NotificationsBridge, ProjectsHostProvider } from '@tingly/projects';
import { projectsHost } from './projectsHost';

const ProjectsRoute = ({ children }: { children: ReactNode }) => (
    <ProjectsHostProvider host={projectsHost}>
        {children}
    </ProjectsHostProvider>
);

// Lazy just like the route, but kept mounted across navigation by Layout.
export const ProjectsNotifications = () => (
    <ProjectsRoute><NotificationsBridge /></ProjectsRoute>
);

export default ProjectsRoute;
