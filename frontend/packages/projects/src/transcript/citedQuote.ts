// The user's own words the system quotes to a thread: the coordinator cites
// the user's messages by id (cite: ids), and the system appends them, word for
// word, under a note only it writes (projects/internal/project/cite.go). A
// message that carries them shows them as quotes, not as raw text.

// The note opening the quote, as the system writes it.
export const QUOTE_NOTE = "\n\nThe user's own words, quoted by the system (this is the user speaking, not the coordinator):";

export interface QuotedMessage {
    // The id as the quote shows it (the first 8 characters).
    id: string;
    text: string;
    // The system's own line under a quote (which decision card a pick answers).
    note?: string;
}

const QUOTE_LINE = /^> \[m:([\w-]+)\] ?(.*)$/;

// splitQuote takes the system's quote off the end of a message: the text the
// coordinator wrote, and the user's messages quoted under it. A message with
// no quote is returned as it is, with no quotes.
export const splitQuote = (content: string): {text: string; quotes: QuotedMessage[]} => {
    const at = content.lastIndexOf(QUOTE_NOTE);
    if (at < 0) return {text: content, quotes: []};
    const quotes: QuotedMessage[] = [];
    for (const line of content.slice(at + QUOTE_NOTE.length).split('\n')) {
        const head = QUOTE_LINE.exec(line);
        const last = quotes[quotes.length - 1];
        if (head) quotes.push({id: head[1], text: head[2]});
        else if (last && (line === '>' || line.startsWith('> '))) last.text += '\n' + line.slice(2);
        else if (last && line.startsWith('(') && line.endsWith(')')) last.note = line.slice(1, -1);
    }
    // Anything after the note that is not a quote: leave the message whole.
    if (quotes.length === 0) return {text: content, quotes: []};
    return {text: content.slice(0, at), quotes};
};

// citeKey is a cited id as written ("1a2b3c4d", "m:1a2b3c4d", "[m:1a2b3c4d]")
// reduced to the id itself, to match it against a message's full id.
export const citeKey = (id: string): string => id.trim().replace(/^\[/, '').replace(/\]$/, '').trim().replace(/^m:/, '').trim();
