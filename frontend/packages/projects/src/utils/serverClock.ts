// The server's clock lives with the transcript (its time marks read it); one
// module, so the offset an API response notes is the one the transcript reads.
export { noteServerDate, resetServerClock, serverNow } from '@tingly/transcript/serverClock';
