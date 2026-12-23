/**
 * Interrupt-and-send: stopping the running turn so a message is answered in a
 * new turn right away (the held chip's Stop-and-send and the transcript's
 * "Send now"). Hidden until we decide the interaction; the stop it sends is
 * now a control — the turn ends and the process, its background tasks and its
 * subagents survive (it used to kill everything attached to the session).
 * Set this to true to bring the controls back.
 */
export const ENABLE_INTERRUPT_SEND = false;
