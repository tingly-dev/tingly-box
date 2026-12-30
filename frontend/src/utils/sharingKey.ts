/** A Sharing Key's name across machines: key ids are row ids per machine, so
 * a remote host's repeat this box's; the Team id carries the host
 * (.design/team.md §14). */
export const keyRef = (key: { team_id: string; key_id?: string; user_id?: string }): string =>
    `${key.team_id}/${key.key_id || `user:${key.user_id ?? ''}`}`;

/** An older remote host lists keys without a key_id: they can be seen, not acted on. */
export const actionable = (key: { key_id?: string; team_id?: string }): boolean => !!key.key_id;
