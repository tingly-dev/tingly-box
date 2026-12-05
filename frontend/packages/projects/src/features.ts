/**
 * Interrupt-and-send: stopping the running turn so a message is answered in a
 * new turn right away (the held chip's Stop-and-send and the transcript's
 * "Send now"). Hidden because the stop does not end only the current reply: it
 * kills everything attached to the Claude Code session — background tasks,
 * subagents and other running work. The server endpoints and send modes stay;
 * set this to true to bring the controls back.
 */
export const ENABLE_INTERRUPT_SEND = false;
