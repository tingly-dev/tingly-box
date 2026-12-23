/** A Sharing Key's name across machines: key ids are row ids per machine, so
 * a remote host's repeat this box's; the Team id carries the host
 * (.design/team.md §14). */
export const keyRef = (key: { team_id: string; key_id: string }): string => `${key.team_id}/${key.key_id}`;
