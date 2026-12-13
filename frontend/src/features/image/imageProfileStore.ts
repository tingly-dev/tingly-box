import { DEFAULT_DRAWING_ID, type ImageProfile } from './imageProfileTypes';
import { USE_MOCK, createWorkspaceCollection } from './imageWorkspaceDb';

// Profiles, shared by the sidebar and the profile pages, kept in the browser
// (imageWorkspaceDb.ts). A page-free module on purpose — the sidebar imports
// it, and must not pull a page into the eager bundle (frontend/CLAUDE.md).
// A reference is its `file`; `previewUrl` is only how the page shows it, and a
// blob: URL does not outlive the page — so it is rebuilt from the file on every
// load. Profiles saved by older builds carry a base64 copy of the same image:
// those are rewritten once without it (a new object, so the store saves it)
// and the rest are fixed in place (the loaded object is what the store
// believes it holds; replacing it would rewrite every profile on every load).
export const reviveProfile = (profile: ImageProfile): ImageProfile => {
    let migrate = false;
    profile.refs.forEach((ref) => {
        if (ref.file && ref.previewUrl.startsWith('data:')) migrate = true;
    });
    const refs = profile.refs.map((ref) => {
        if (ref.mask?.file) ref.mask.previewUrl = URL.createObjectURL(ref.mask.file);
        if (!ref.file) return ref;
        const previewUrl = URL.createObjectURL(ref.file);
        if (migrate) return { ...ref, previewUrl };
        ref.previewUrl = previewUrl;
        return ref;
    });
    return migrate ? { ...profile, refs } : profile;
};

const store = createWorkspaceCollection<ImageProfile>(
    'profiles',
    USE_MOCK ? () => import('@/mocks/image/profiles').then((module) => module.mockProfiles()) : null,
    reviveProfile,
);

export const useImageProfiles = store.useItems;
export const useImageProfilesReadFailed = store.useReadFailed;
export const useImageProfilesReady = store.useReady;

export const createImageProfile = (fields: Omit<ImageProfile, 'id' | 'updatedAt'>): ImageProfile => {
    const profile: ImageProfile = {
        ...fields,
        id: Math.random().toString(36).slice(2, 10),
        updatedAt: Date.now(),
    };
    store.set([...store.get(), profile]);
    return profile;
};

// Called after both stores have hydrated. The history itself stays in Playground.
export const ensureDefaultDrawing = (build: () => ImageProfile | undefined) => {
    if (store.get().some(profile => profile.id === DEFAULT_DRAWING_ID)) return;
    const drawing = build();
    if (drawing) store.set([...store.get(), drawing]);
};

export const updateImageProfile = (id: string, patch: Partial<Omit<ImageProfile, 'id'>>) => {
    if (id === DEFAULT_DRAWING_ID && patch.name !== undefined) return;
    const current = store.get().find(profile => profile.id === id);
    if (!current) return;
    // Mounting the editor is not an edit (old profiles omit default effort).
    const previous = { ...current, reasoningEffort: current.reasoningEffort ?? 'auto' };
    if ((Object.keys(patch) as Array<keyof typeof patch>).every(key => previous[key] === patch[key])) return;
    store.set(store.get().map(profile => profile === current ? { ...profile, ...patch, updatedAt: Date.now() } : profile));
};

export const removeImageProfile = (id: string) => {
    if (id === DEFAULT_DRAWING_ID) return;
    store.set(store.get().filter((profile) => profile.id !== id));
};
