// Credentials → System / Tools (.design/credentials-section.md). The list is
// metadata only; a value reaches the browser only through reveal or rotate,
// which the server audits.
import type {components} from '../client/schema';
import {controlApi} from './openapi';

export type Credential = components['schemas']['Credential'];
export type CredentialKind = 'system' | 'tools';

type Result<T> = {success: boolean; data?: T; error?: string};
type SecretResult = {success: boolean; value?: string; error?: string};

export const listCredentials = async (kind: CredentialKind): Promise<Result<Credential[]>> =>
    controlApi((client, headers) => client.GET('/api/v1/credentials', {params: {query: {kind}}, headers}));

export const revealCredential = async (id: string): Promise<SecretResult> =>
    controlApi((client, headers) => client.POST('/api/v1/credentials/reveal', {body: {id}, headers}));

// A rotated user token is this browser's login: the caller passes it to
// useAuth().login, the one place that stores it.
export const rotateCredential = async (id: string): Promise<SecretResult> =>
    controlApi((client, headers) => client.POST('/api/v1/credentials/rotate', {body: {id}, headers}));
