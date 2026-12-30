import {Box, Typography} from '@mui/material';
import {fontMono, fontSizes} from '@tingly/ui/theme/fonts';
import {createContext, useContext, useState} from 'react';
import type {ReactNode} from 'react';
import {useTranslation} from 'react-i18next';
import {useTranscriptHost} from './context';
import type {TranscriptEntry} from './model';
import {citeKey, type QuotedMessage} from './citedQuote';
import {exactLabel, metaTime} from './timeMarks';
import { chatRule } from './chatTokens';

// A quote longer than this reads folded to its first lines; a click opens it.
const FOLD_CHARS = 240;
const FOLD_LINES = 3;

// The user's messages a transcript has loaded, for a quote to find what an id
// names (a cited message is almost always recent, so on the loaded page).
const LoadedMessages = createContext<TranscriptEntry[]>([]);
export const LoadedMessagesProvider = LoadedMessages.Provider;

// MessageQuote is one of the user's messages shown as a compact quote: its
// id, time and where it came from over its text, folded to its first lines
// when long (the whole on hover; a click opens it), and the system's note
// under it. The blockquote's rule and secondary text; no colour of its own.
export const MessageQuote = ({id, text: raw, at, source, note}: {id: string; text: string; at?: string; source?: ReactNode; note?: ReactNode}) => {
    const {i18n} = useTranslation();
    const [open, setOpen] = useState(false);
    const text = raw.trim();
    const long = text.length > FOLD_CHARS || text.split('\n').length > FOLD_LINES;
    const time = at ? metaTime(at, i18n.language) : undefined;
    const shortId = citeKey(id).slice(0, 8);
    const toggle = () => long && setOpen((v) => !v);
    return (
        <Box data-cited={shortId} sx={{pl: 1.5, borderLeft: chatRule.quote, borderColor: 'divider', '& + &': {mt: 0.75}}}>
            <Box sx={{display: 'flex', alignItems: 'center', flexWrap: 'wrap', columnGap: 0.75, color: 'text.secondary', fontSize: fontSizes.sm}}>
                <Box component="span" sx={{fontFamily: fontMono}}>m:{shortId}</Box>
                {time && <><span aria-hidden>·</span><Box component="time" dateTime={at} title={exactLabel(at ?? '', i18n.language)}>{time}</Box></>}
                {source && <><span aria-hidden>·</span><Box component="span" sx={{display: 'inline-flex', minWidth: 0}}>{source}</Box></>}
            </Box>
            {text && (
                <Typography
                    variant="body2"
                    title={long && !open ? text : undefined}
                    onClick={toggle}
                    onKeyDown={long ? (e) => (e.key === 'Enter' || e.key === ' ') && (e.preventDefault(), toggle()) : undefined}
                    role={long ? 'button' : undefined}
                    tabIndex={long ? 0 : undefined}
                    aria-expanded={long ? open : undefined}
                    sx={{
                        color: 'text.secondary', whiteSpace: 'pre-wrap', wordBreak: 'break-word', fontSize: fontSizes.md,
                        ...(long && {cursor: 'pointer'}),
                        ...(long && !open && {display: '-webkit-box', WebkitLineClamp: FOLD_LINES, WebkitBoxOrient: 'vertical', overflow: 'hidden'}),
                    }}
                >
                    {text}
                </Typography>
            )}
            {note && <Typography variant="caption" component="div" sx={{color: 'text.secondary'}}>{note}</Typography>}
        </Box>
    );
};

// QuoteList is a run of quotes under a caption saying what they are.
export const QuoteList = ({label, children}: {label?: ReactNode; children: ReactNode}) => (
    <Box data-cited-quotes>
        {label && <Typography variant="caption" component="div" sx={{color: 'text.secondary', mb: 0.5}}>{label}</Typography>}
        {children}
    </Box>
);

// CitedQuotes shows the user's messages a coordinator's call cites, or a
// message to a thread quotes, each as a quote. The text, time and source come
// from the loaded conversation when the id is there; quoted is what the
// message itself quotes, used otherwise (a thread does not load the
// coordinator's conversation).
export const CitedQuotes = ({ids, quoted = []}: {ids: string[]; quoted?: QuotedMessage[]}) => {
    const {t} = useTranslation();
    const {messageSource} = useTranscriptHost();
    const loaded = useContext(LoadedMessages);
    if (ids.length === 0) return null;
    return (
        <QuoteList label={t('projects.transcript.cited', {defaultValue: 'The user’s own words, quoted to the thread'})}>
            {ids.map((id) => {
                const key = citeKey(id);
                const entry = key ? loaded.find((e) => e.id?.startsWith(key)) : undefined;
                const fallback = quoted.find((q) => q.id.startsWith(key) || key.startsWith(q.id));
                const source = entry && (entry.imSource ? messageSource?.(entry) : t('projects.transcript.citedWeb', {defaultValue: 'Web'}));
                return <MessageQuote key={id} id={entry?.id ?? id} text={entry?.content ?? fallback?.text ?? ''} at={entry?.timestamp} source={source} note={entry?.context ?? fallback?.note}/>;
            })}
        </QuoteList>
    );
};
