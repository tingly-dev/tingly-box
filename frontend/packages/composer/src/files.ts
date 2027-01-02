// What the composer does with files before they go to the host: sizes, the
// per-file limit check and turning a long paste into a text file.

/** A paste longer than this many characters or lines is attached as a file instead of typed in. */
export const PASTE_AS_FILE_CHARS = 4000;
export const PASTE_AS_FILE_LINES = 40;

export const lineCount = (text: string): number => text.split('\n').length;

/** Whether a paste is long enough to attach as a file. */
export const isLongText = (text: string): boolean => text.length > PASTE_AS_FILE_CHARS || lineCount(text) > PASTE_AS_FILE_LINES;

/** A long paste as the file it is attached as. */
export const pastedTextFile = (text: string): File => new File([text], 'pasted-text.txt', { type: 'text/plain' });

function trim(x: number): string {
    return x >= 100 ? String(Math.round(x)) : x.toFixed(1).replace(/\.0$/, '');
}

/** 1536 → "1.5 KB". */
export function formatBytes(n: number): string {
    if (n >= 1 << 30) return `${trim(n / (1 << 30))} GB`;
    if (n >= 1 << 20) return `${trim(n / (1 << 20))} MB`;
    if (n >= 1 << 10) return `${trim(n / (1 << 10))} KB`;
    return `${n} B`;
}

/** A file over the limit, with how far past it is. */
export interface RejectedUpload {
    file: File;
    size: number;
    /** Bytes over the limit (always > 0). */
    over: number;
}

/**
 * Splits files into those within `limit` bytes and those over it, so an
 * oversized file is refused before its bytes go up instead of after the
 * upload fails.
 */
export function splitBySize(files: File[], limit: number): { accepted: File[]; rejected: RejectedUpload[] } {
    const accepted: File[] = [];
    const rejected: RejectedUpload[] = [];
    for (const file of files) {
        if (file.size > limit) rejected.push({ file, size: file.size, over: file.size - limit });
        else accepted.push(file);
    }
    return { accepted, rejected };
}
